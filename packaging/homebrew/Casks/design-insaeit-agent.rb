cask "design-insaeit-agent" do
  version "0.1.20"
  sha256 "0000000000000000000000000000000000000000000000000000000000000000" # replaced by scripts/release-macos.sh

  url "https://github.com/vineeth-arch/di-coding-agent/releases/download/v#{version}/Design-Insaeit-Agent-#{version}-arm64.dmg"
  name "Design Insaeit Agent"
  desc "Desktop coding agent"
  homepage "https://github.com/vineeth-arch/di-coding-agent"

  auto_updates true
  depends_on arch: :arm64
  depends_on macos: :ventura

  app "Design Insaeit Agent.app"

  # Builds are ad-hoc signed (no Apple Developer ID), so drop the quarantine flag Gatekeeper would block on.
  postflight_steps do
    run "/usr/bin/xattr",
        args:         ["-dr", "com.apple.quarantine", "/Applications/Design Insaeit Agent.app"],
        must_succeed: false
  end

  zap trash: "~/Library/Application Support/Design Insaeit Agent"
end
