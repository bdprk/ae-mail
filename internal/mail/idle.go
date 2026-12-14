package mail

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

const (
	idleRenewInterval = 14 * time.Minute
	noopPollInterval  = 30 * time.Second
)

// WatchFolder maintains a dedicated IMAP IDLE connection for folder and invokes
// onChange whenever the server pushes mailbox updates (new mail or expunge).
// If the server does not advertise IDLE, it falls back to periodic NOOP polling.
func WatchFolder(ctx context.Context, account Account, secret, folder string, onChange func()) error {
	if folder == "" {
		folder = "INBOX"
	}
	notifyCh := make(chan struct{}, 1)
	signalChange := func() {
		select {
		case notifyCh <- struct{}{}:
		default:
		}
	}

	opts := &imapclient.Options{
		UnilateralDataHandler: &imapclient.UnilateralDataHandler{
			Mailbox: func(data *imapclient.UnilateralDataMailbox) {
				if data != nil && data.NumMessages != nil {
					signalChange()
				}
			},
			Expunge: func(seqNum uint32) {
				signalChange()
			},
		},
	}

	conn, caps, err := dialIdleClient(ctx, account, secret, opts)
	if err != nil {
		return err
	}
	defer func() {
		_ = conn.Logout().Wait()
		_ = conn.Close()
	}()

	if _, err := conn.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return fmt.Errorf("mail: idle select %q: %w", folder, err)
	}

	hasIdle := caps.Has(imap.CapIdle) || caps.Has(imap.CapIMAP4rev2)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if hasIdle {
			idleCmd, err := conn.Idle()
			if err != nil {
				return fmt.Errorf("mail: start idle on %q: %w", folder, err)
			}
			timer := time.NewTimer(idleRenewInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				_ = idleCmd.Close()
				return ctx.Err()
			case <-notifyCh:
				timer.Stop()
				if err := idleCmd.Close(); err != nil {
					return err
				}
				if onChange != nil {
					onChange()
				}
			case <-timer.C:
				if err := idleCmd.Close(); err != nil {
					return err
				}
			}
			continue
		}

		timer := time.NewTimer(noopPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-notifyCh:
			timer.Stop()
			if onChange != nil {
				onChange()
			}
		case <-timer.C:
			if err := conn.Noop().Wait(); err != nil {
				return err
			}
			select {
			case <-notifyCh:
				if onChange != nil {
					onChange()
				}
			default:
			}
		}
	}
}

func dialIdleClient(ctx context.Context, account Account, secret string, opts *imapclient.Options) (*imapclient.Client, imap.CapSet, error) {
	addr := net.JoinHostPort(account.IMAP.Host, fmt.Sprintf("%d", account.IMAP.Port))
	tlsCfg := tlsConfigForHost(account.IMAP.Host)
	dialOpts := *opts
	dialOpts.TLSConfig = tlsCfg

	var (
		conn *imapclient.Client
		err  error
	)
	switch account.IMAP.TLS {
	case TLSNone:
		conn, err = imapclient.DialInsecure(addr, &dialOpts)
	case TLSStartTLS:
		conn, err = imapclient.DialStartTLS(addr, &dialOpts)
	default:
		conn, err = imapclient.DialTLS(addr, &dialOpts)
	}
	if err != nil {
		return nil, nil, err
	}

	username := account.Username
	if username == "" {
		username = account.Email
	}
	if account.Auth == "oauth2" {
		sasl := oauthSASLClient(conn, account, secret)
		err = conn.Authenticate(sasl)
	} else {
		err = conn.Login(username, secret).Wait()
	}
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	caps, _ := conn.Capability().Wait()
	if caps == nil {
		caps = conn.Caps()
	}
	return conn, caps, nil
}
