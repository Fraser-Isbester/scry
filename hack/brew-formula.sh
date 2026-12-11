#!/usr/bin/env bash
# Writes the Homebrew formula of a release to stdout, from its checksums.
#
#   brew-formula.sh v1.2.3 dist/checksums.sha256
#
# The formula installs the released binaries: nothing is built on the machine
# of whoever installs it.
set -euo pipefail

version=${1:?version, as tagged}
sums=${2:?checksums file}
tap=${TAP:-Fraser-Isbester/homebrew-tap}
base="https://github.com/$tap/releases/download/k9r-$version"

sum() {
  local s
  s=$(awk -v f="$1" '$2 == f { print $1 }' "$sums")
  [ -n "$s" ] || { echo "no checksum for $1 in $sums" >&2; exit 1; }
  echo "$s"
}

# Resolved first: a missing checksum must fail the script, and a failure
# inside the heredoc would not.
darwin_arm64=$(sum k9r_Darwin_arm64.tar.gz)
darwin_amd64=$(sum k9r_Darwin_amd64.tar.gz)
linux_arm64=$(sum k9r_Linux_arm64.tar.gz)
linux_amd64=$(sum k9r_Linux_amd64.tar.gz)

cat <<FORMULA
class K9r < Formula
  desc "Operational Kubernetes harness for fleets of clusters"
  homepage "https://github.com/$tap"
  version "${version#v}"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "$base/k9r_Darwin_arm64.tar.gz"
      sha256 "$darwin_arm64"
    end
    on_intel do
      url "$base/k9r_Darwin_amd64.tar.gz"
      sha256 "$darwin_amd64"
    end
  end

  on_linux do
    on_arm do
      url "$base/k9r_Linux_arm64.tar.gz"
      sha256 "$linux_arm64"
    end
    on_intel do
      url "$base/k9r_Linux_amd64.tar.gz"
      sha256 "$linux_amd64"
    end
  end

  def install
    bin.install "k9r"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/k9r version -s")
  end
end
FORMULA
