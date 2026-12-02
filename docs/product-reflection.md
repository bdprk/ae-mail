# Product reflection: what makes a mail client feel classic

AE Mail 1.0.8 is a solid native client: local cache, automatic discovery,
native rich mail, inline images, attachments, bulk actions, keyboard shortcuts,
undo send, conversation view, and inline quick reply. The next question is not
"what feature is missing" but "what would make this feel inevitable to use
every day."

## What the best clients actually do

### Gmail

- Conversation-first: replies are one row, not ten.
- Undo is the default for destructive actions, especially send.
- Keyboard shortcuts are discoverable and consistent.
- Search is a first-class product, with operators and fast results.
- Labels and filters make organization cheap.

### Apple Mail

- Native controls, native menus, native performance.
- A calm three-pane layout with strong typography.
- Privacy is visible: remote content is blocked, tracking is treated as
  hostile.
- VIP/flagging is lightweight and local.

### Spark / Superhuman

- Triage is the product: snooze, send later, follow-up reminders, quick reply.
- Keyboard-first flows with visible shortcuts.
- Smart inboxes reduce the cost of deciding what matters.
- Sending is treated as a workflow, not a one-shot action.

### Thunderbird

- Automatic server configuration is a core feature, not an advanced setting.
- The client respects local control and extensibility.
- It is willing to be plain and predictable.

## Where AE Mail already competes

- Native MyGo UI, no Chromium, low memory.
- Thunderbird-style discovery, including self-hosted domains.
- Local SQLite cache and offline reading.
- Rich HTML reading with inline images and remote images that load by default,
  with a Settings opt-out.
- Attachments that open and save.
- Bulk actions, keyboard shortcuts, undo send.
- No telemetry, no server, credentials in Windows Credential Manager.

These are real differentiators. The gap is not raw capability; it is the
*shape* of the daily workflow.

## Conversations, shipped in 1.0.7

Every mainstream client groups replies. AE Mail now does too:

- Threads are built from `Message-ID`, `In-Reply-To`, and `References`, with a
  normalized-subject fallback only when headers are missing.
- The list shows one row per conversation with the latest sender, snippet,
  unread state, attachment marker, and message count.
- The reading pane exposes the whole thread through a "conversation" menu, so
  earlier context is one click away.
- Conversation view is on by default and can be switched off in Settings.
- Bulk actions apply to the rows the list shows, which keeps the mental model
  simple: select what you see, act on what you selected.

The next thread work is presentational: expand the latest message and show
earlier ones as collapsed cards in the reading pane, rather than only through a
menu. That is a refinement, not a missing foundation.

## Second tier: triage and sending

- **Snooze**: hide a conversation until a chosen time, then bring it back to
  the inbox. Local-first, no server dependency.
- **Send later**: schedule from the outbox with a visible queue.
- **Quick reply** (shipped in 1.0.8): a one-line reply box at the bottom of
  the reader; Enter sends, and transient failures fall back to the outbox.
- **Follow-up reminders**: surface sent conversations with no reply after a
  few days.
- **Search operators**: `from:`, `subject:`, `has:attachment`, `is:unread`,
  and saved searches.

## Third tier: confidence and craft

- A visible "why did sync fail" explanation with one retry, not a raw IMAP
  error.
- Per-sender image preference, remembered locally, for users who turn
  automatic remote images off.
- A real empty state for every folder and search.
- A shortcut reference that is reachable from the keyboard and from Settings.
- A calm, consistent motion vocabulary: 150 ms for color/opacity, 200–250 ms
  for small spatial moves, no infinite decorative animation.
- A final logo and app icon pass; the current envelope mark is a placeholder.

## Design principles to hold

1. **One clear action per surface.** The list triages; the reader reads; the
   composer writes. Do not turn every surface into a dashboard.
2. **Undo over confirmation.** Destructive actions should be reversible for a
   short window, not blocked by a dialog.
3. **Keyboard first, mouse optional.** J/K, C, R, A, F, E, S, / should cover
   the daily loop.
4. **Local by default.** No server, no telemetry, no script execution; remote
   images load by default but can be disabled.
5. **Native over web.** No embedded browser for mail; HTML is parsed into
   native rich text.
6. **Quiet visual language.** Warm paper surfaces, one accent, strong
   typography, generous spacing, no decorative chrome.

## Metrics worth watching

- Time from launch to first readable message.
- Time from selection to readable body.
- Number of actions needed to archive/delete/reply to a conversation.
- Percentage of sessions that use only the keyboard.
- Crash-free sessions and sync failures per 1,000 accounts.
- Installer size and idle memory.

## Recommended next release

1. Snooze and send later, both local-first.
2. Per-sender image preference for users who disable automatic images.
3. Collapsed earlier messages in the conversation reading pane.
4. Search operators and saved searches.
5. A final logo/icon and motion pass.

AE Mail does not need to become a Superhuman clone. It needs to make the
ordinary loop—open, scan, read, reply, file—feel shorter, calmer, and more
reversible than the alternatives. That is what people remember as "classic."
