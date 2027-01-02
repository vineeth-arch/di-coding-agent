# Deferred work

Group D of the review in `docs/T3CODE-REVIEW.md` (branch `claude/quirky-wright-8a6d7h`). None of it is started. Each one opens the app to other people, devices or accounts, so each needs its own security design first.

| Item | What it is | Decide before building |
|---|---|---|
| Client guest link | A client opens one thread or preview without an account | What a guest can see, how the link expires and is revoked, and that a guest can never start an agent |
| Phone access by QR code | Pair a phone by scanning a code | How a lost phone is unpaired. Until then, `scripts/mobile.sh` serves the app to your own Tailscale devices |
| Several accounts per provider | Switch between two logins of the same agent | Where each login is kept, and that automatic switching never moves work from a client's account to another |
