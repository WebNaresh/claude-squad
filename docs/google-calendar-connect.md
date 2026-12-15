# Google Calendar for call tasks (`cs whatsapp calendar`)

Why: the developer does not do calls or meetings (2026-12-15). cs replies never
promise one; only when a customer is still stuck after the guide and video does
cs label the chat CALL and book a 30-minute "Call <name>" task for the developer
at the next free slot (10:00–19:30 IST). The customer is never told a time.

Without any setup the task arrives as a message on the developer's own WhatsApp
with an "Add to Google Calendar" link (one tap). Connecting lets cs read free
time and add the event itself.

## One-time setup: the OAuth client

Google only lets an app use a calendar through an OAuth client the owner creates.

1. console.cloud.google.com → pick or create a project (e.g. "cs-calendar").
2. APIs & Services → Library → **Google Calendar API** → Enable.
3. APIs & Services → OAuth consent screen (Google Auth Platform):
   - User type **External**, app name "cs", support email = your account.
   - Scopes can stay empty (cs asks for them at sign-in).
   - Audience → Test users → add the Google account whose calendar you use.
     Leave the app in **Testing**: no Google review is needed for your own account.
     (Testing tokens expire after 7 days: run `cs whatsapp calendar connect`
     again when the status says so, or publish the app to Production, which for
     calendar scopes shows an "unverified app" warning but works for you.)
4. Credentials → Create credentials → OAuth client ID → Application type
   **Desktop app** → Create → **Download JSON**.
5. Save it as `~/.claude-squad/google-calendar-client.json` (chmod 600).
6. `cs whatsapp calendar connect` → sign in, allow → status shows the calendar.

## This Mac (2026-12-15)

Connected to bhosalenaresh73@gmail.com through the existing Google Cloud project
`oddo-hackathon-468413` (the account was at its project limit), OAuth client "cs"
(Desktop). The project owner signs in without being a test user (the Add users
Save in the console did nothing). Still in Testing: if call tasks start saying
"calendar failed", run `cs whatsapp calendar connect` again.

## Commands

- `cs whatsapp calendar` / `status`: connected or not, and to which calendar.
- `connect` / `disconnect` (disconnect also revokes the token at Google).
- `task <name> <number> <what>`: book one by hand (same as CALL does).

Token and the booked-task list: `~/.claude-squad/whatsapp/calendar.json` (0600).
Code: `session/whatsapp/calendar.go`; the reply rule is `callRule` in `drafts.go`,
the guard `callPromise` in `calendar.go`.
