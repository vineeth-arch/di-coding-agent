# Homebrew cask

One-time setup of the tap (needs the owner's GitHub login):

```sh
gh repo create vineeth-arch/homebrew-tap --public --clone
cd homebrew-tap
mkdir Casks && cp /path/to/di-coding-agent/packaging/homebrew/Casks/design-insaeit-agent.rb Casks/
git add . && git commit -m "design-insaeit-agent cask" && git push
```

Install:

```sh
brew install --cask vineeth-arch/tap/design-insaeit-agent
```

`scripts/release-macos.sh` bumps `version` and `sha256` in the tap on every release, but only when the tap repo exists. The cask sets `auto_updates true`, so `brew upgrade` leaves updates to the in-app updater (use `brew upgrade --cask --greedy` to force).
