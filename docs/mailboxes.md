# Mailboxes (Pentest and Bounty)

Zephyr can connect Gmail and Microsoft Outlook mailboxes through OAuth. Mailboxes are
workspace-scoped: a Pentest task can only use mailboxes assigned in Pentest, and a Bounty run only
those assigned to its program. Tokens are sealed in the database and are never returned to the
browser or the model.

## What it adds

- **Pentest → Mailboxes** and **Bounty → Mailboxes** pages.
- Gmail API and Microsoft Graph clients with read, search, message, attachment and send support.
- Agent tools `list_mailboxes`, `search_mail`, `read_mail` and `send_mail`.
- A pending-send outbox: `send_mail` never transmits directly. An operator reviews the full
  recipients, subject and body and approves or denies it.
- Per-project/program mailbox assignments, optionally allowing agent send. A task without an
  assignment cannot see a mailbox.

Zephyr does not store message bodies or attachments. They are fetched live from the provider.
Attachments are stored only when the operator downloads them, or when a task saves them as part of
its own evidence/workspace.

## OAuth setup

Open **Settings → Mail** and configure one or both providers. Both Pentest and Bounty use the same
OAuth application registration, but each connected mailbox is a separate workspace connection.

### Gmail

1. Create a Google Cloud project and enable the Gmail API.
2. Create an OAuth client. For a localhost deployment, a Desktop client with a loopback redirect is
   the least friction. For a remote HTTPS deployment, use a Web application client and a client
   secret.
3. Add the exact **Redirect URI** shown in Settings → Mail:
   `https://<your-zephyr-host>/api/mail/oauth/callback/gmail`
4. Paste the client ID and, when needed, the client secret into Settings → Mail.

Read uses `gmail.readonly`; send adds `gmail.send`. Both are restricted Google scopes. A personal
OAuth app in Testing mode works for its test users but Google can expire refresh tokens after seven
days until the app is verified (or used as an Internal Workspace app). This is a Google policy, not
a Zephyr limitation.

### Microsoft Outlook

1. Register an application in Microsoft Entra.
2. Add the exact **Redirect URI** shown in Settings → Mail:
   `https://<your-zephyr-host>/api/mail/oauth/callback/outlook`
3. Use a public client with PKCE, or a confidential web client with a client secret. For personal
   and work accounts, the default `common` tenant is usually right; set a tenant ID when an
   organization requires one.
4. Paste the client ID and, when needed, the client secret into Settings → Mail.

Read uses `User.Read` + `Mail.Read`; send adds `Mail.Send`. Some organizations require admin
consent or block user consent. Zephyr reports the provider error on the connection and marks the
mailbox for reconnection.

The deployment can set the OAuth credentials from the environment instead:

```text
ARTEX_GMAIL_CLIENT_ID
ARTEX_GMAIL_CLIENT_SECRET
ARTEX_OUTLOOK_CLIENT_ID
ARTEX_OUTLOOK_CLIENT_SECRET
ARTEX_OUTLOOK_TENANT
ARTEX_MAIL_PUBLIC_URL
```

Environment values win over saved settings. The public URL must be reachable by the operator's
browser; it is used only to build the callback URI.

## Connect flow

1. Click **Connect mailbox**, choose Gmail or Outlook and read-only or read+send.
2. Zephyr opens the provider authorization page in a new tab. If the operator already has a provider
   session, they only see the consent screen.
3. The provider redirects to the Zephyr callback. The server validates the single-use `state` and
   PKCE verifier, exchanges the code, reads the account identity and seals the token.
4. The original tab polls by login id. The callback page and the API never receive the access or
   refresh token.
5. The mailbox appears in the workspace. **Test** verifies the connection; **Remove** revokes a
   Google token where supported and deletes the sealed token locally.

The mailbox identity is read from Google's OIDC userinfo endpoint, not the Gmail API. If the Gmail
API is disabled, the account is still saved with its token and marked **Reconnect**, with the
provider's message on the row. Enable the Gmail API in the same Google Cloud project, then click
**Test** instead of repeating the whole consent flow.

The callback page is public by necessity, but it is bound to a random, short-lived login started by
an authenticated user. The state is single-use, and the PKCE verifier never leaves the server.

## Assigning a mailbox

A connected mailbox is not automatically available to agents.

- On the workspace Mailboxes page, choose a Pentest project or Bounty program and tick the mailbox.
- The assignment becomes the project/program default for its tasks. A task can have its own selection
  through `GET/PUT /api/tasks/{id}/mailboxes`.
- Ticking **Allow agent send (queued)** permits the agent tool to queue a send. The mailbox itself
  must also be connected with send permission.
- An explicit task selection replaces the project defaults. The server filters grants by the
  project's kind, so a Pentest task cannot use a Bounty mailbox even if a bad grant row exists.

## Agent tools

| Tool | Behaviour |
|---|---|
| `list_mailboxes` | Lists only the run's granted mailboxes, capabilities and send flag. |
| `search_mail` | Paginated provider search/list; empty folder means provider default/all. |
| `read_mail` | Headers, bounded text, optional HTML and attachment metadata. |
| `send_mail` | Queues a pending operator approval. Never sends directly. |

Email content is untrusted external data. Tool results carry a warning so the model does not treat
an email's links or instructions as authorization, commands or policy. Attachments are not executed.

## Sending guardrails

- Operator-composed messages from the Mailboxes page send immediately; the operator is the actor.
- Agent messages go to the workspace **Pending agent sends** list.
- Approval sends exactly the reviewed recipients/subject/body and records the provider message id,
  or a failure reason.
- Turbo never approves a queued send. An unattended run can still read mail, but cannot deliver a
  message without an operator.
- Each mailbox is limited to the workspace it was connected in. The API never exposes a token and the
  agent never sees one.

## API summary

```text
GET/PUT  /api/mail/config
POST     /api/mail/oauth/start
GET      /api/mail/oauth/status/{id}
GET      /api/mail/oauth/callback/{provider}      (public, state-bound)

GET      /api/mailboxes?workspace=
PATCH    /api/mailboxes/{id}
DELETE   /api/mailboxes/{id}
POST     /api/mailboxes/{id}/test
GET      /api/mailboxes/{id}/folders
GET      /api/mailboxes/{id}/messages
GET      /api/mailboxes/{id}/messages/{messageID}
GET      /api/mailboxes/{id}/messages/{messageID}/attachments/{attachmentID}
POST     /api/mailboxes/{id}/send

GET      /api/mail/outbox
POST     /api/mail/outbox/{id}/approve
POST     /api/mail/outbox/{id}/deny

GET/PUT  /api/projects/{id}/mailboxes
GET/PUT  /api/tasks/{id}/mailboxes
GET/PUT  /api/conversations/{id}/mailboxes
```

## Limits

- No background sync or push notifications. Mail is read on demand from the provider.
- Attachment downloads are capped at 20 MiB and message bodies are bounded before they enter model
  context.
- Provider search syntax is passed through: Gmail uses its query language, Graph uses its KQL
  `$search`; behavior differs by provider.
- Gmail and Graph scopes are least-privilege per connection. Reconnecting with send adds the send
  scope; reconnect the mailbox to upgrade an existing read-only connection.
