package mail

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	defaultPoolMaxPerAccount = 3
	defaultPoolMaxIdleAge    = 4 * time.Minute
)

type pooledClient struct {
	client   *Client
	secret   string
	lastUsed time.Time
}

// Pool maintains reusable authenticated IMAP connections per account.
type Pool struct {
	mu            sync.Mutex
	idle          map[string][]*pooledClient
	maxPerAccount int
	maxIdleAge    time.Duration
	closed        bool
}

// NewPool creates an IMAP connection pool.
func NewPool(maxPerAccount int) *Pool {
	if maxPerAccount <= 0 {
		maxPerAccount = defaultPoolMaxPerAccount
	}
	return &Pool{
		idle:          make(map[string][]*pooledClient),
		maxPerAccount: maxPerAccount,
		maxIdleAge:    defaultPoolMaxIdleAge,
	}
}

func poolKey(account Account) string {
	if strings.TrimSpace(account.ID) != "" {
		return account.ID
	}
	return strings.ToLower(strings.TrimSpace(account.Email)) + "|" + account.IMAP.Host
}

// Do borrows a reusable IMAP connection for account, executes fn, and returns
// the connection to the pool. If a reused connection fails with a transport
// error, Do dials a fresh connection and retries fn once.
func (p *Pool) Do(ctx context.Context, account Account, secret string, fn func(*Client) error) error {
	key := poolKey(account)
	client, reused, err := p.acquire(ctx, key, account, secret)
	if err != nil {
		return err
	}

	err = fn(client)
	if err == nil {
		p.release(key, client, secret)
		return nil
	}

	if reused && isConnectionError(err) {
		_ = client.Close()
		fresh, dialErr := Connect(ctx, account, secret)
		if dialErr != nil {
			return dialErr
		}
		retryErr := fn(fresh)
		if retryErr == nil {
			p.release(key, fresh, secret)
			return nil
		}
		if isConnectionError(retryErr) {
			_ = fresh.Close()
		} else {
			p.release(key, fresh, secret)
		}
		return retryErr
	}

	if isConnectionError(err) {
		_ = client.Close()
	} else {
		p.release(key, client, secret)
	}
	return err
}

func (p *Pool) acquire(ctx context.Context, key string, account Account, secret string) (*Client, bool, error) {
	now := time.Now()
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, false, errors.New("mail: connection pool is closed")
	}
	list := p.idle[key]
	for len(list) > 0 {
		entry := list[len(list)-1]
		list = list[:len(list)-1]
		if entry.secret != secret || now.Sub(entry.lastUsed) > p.maxIdleAge {
			_ = entry.client.Close()
			continue
		}
		p.idle[key] = list
		p.mu.Unlock()
		return entry.client, true, nil
	}
	delete(p.idle, key)
	p.mu.Unlock()

	client, err := Connect(ctx, account, secret)
	if err != nil {
		return nil, false, err
	}
	return client, false, nil
}

func (p *Pool) release(key string, client *Client, secret string) {
	if client == nil {
		return
	}
	p.mu.Lock()
	if p.closed || len(p.idle[key]) >= p.maxPerAccount {
		p.mu.Unlock()
		_ = client.Close()
		return
	}
	p.idle[key] = append(p.idle[key], &pooledClient{
		client:   client,
		secret:   secret,
		lastUsed: time.Now(),
	})
	p.mu.Unlock()
}

// CloseAccount closes all idle connections for an account.
func (p *Pool) CloseAccount(accountID string) {
	p.mu.Lock()
	list := p.idle[accountID]
	delete(p.idle, accountID)
	p.mu.Unlock()
	for _, entry := range list {
		_ = entry.client.Close()
	}
}

// Close closes every idle connection in the pool.
func (p *Pool) Close() {
	p.mu.Lock()
	p.closed = true
	all := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, list := range all {
		for _, entry := range list {
			_ = entry.client.Close()
		}
	}
}

// IdleCount returns the number of currently idle connections for an account.
func (p *Pool) IdleCount(accountID string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.idle[accountID])
}

func isConnectionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "use of closed network connection") ||
		strings.Contains(msg, "client is closed") ||
		strings.Contains(msg, "eof")
}
