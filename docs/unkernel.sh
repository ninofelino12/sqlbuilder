#!/usr/bin/env sh
set -eu

GO_VERSION="${GO_VERSION:-1.27.5}"

log() {
  printf "\n==> %s\n" "$1"
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *)
      echo "Arsitektur tidak didukung otomatis: $(uname -m)" >&2
      exit 1
      ;;
  esac
}

ARCH="$(detect_arch)"
SUDO=""
if [ "$(id -u)" -ne 0 ] && need_cmd sudo; then
  SUDO="sudo"
fi

log "1. Menyiapkan direktori kerja & cache Go"
mkdir -p "$HOME/projects" "$HOME/go/bin" "$HOME/go/src" "$HOME/go/pkg" "$HOME/go/cache"

log "2. Menginstal paket dasar & GitHub CLI (gh)"
if need_cmd apt-get; then
  $SUDO apt-get update -y
  $SUDO apt-get install -y --no-install-recommends ca-certificates curl git gh
elif need_cmd apk; then
  $SUDO apk add --no-cache ca-certificates curl git github-cli
else
  echo "Manajer paket tidak dikenali (butuh apt-get atau apk)." >&2
  exit 1
fi

log "3. Menginstal / memperbarui Golang (${GO_VERSION} untuk linux-${ARCH})"
CURRENT_GO=""
if need_cmd go; then
  CURRENT_GO="$(go version | awk '{print $3}' | sed 's/^go//')"
fi

if [ "$CURRENT_GO" != "$GO_VERSION" ]; then
  TARBALL="go${GO_VERSION}.linux-${ARCH}.tar.gz"
  URL="https://go.dev/dl/${TARBALL}"
  curl -fsSL "$URL" -o "/tmp/${TARBALL}"
  $SUDO rm -rf /usr/local/go
  $SUDO tar -C /usr/local -xzf "/tmp/${TARBALL}"
  rm -f "/tmp/${TARBALL}"
else
  echo "Go ${GO_VERSION} sudah terpasang."
fi

export PATH="/usr/local/go/bin:$HOME/go/bin:$PATH"

PROFILE="$HOME/.profile"
[ -f "$HOME/.bashrc" ] && PROFILE="$HOME/.bashrc"

add_line_if_missing() {
  line="$1"
  file="$2"
  touch "$file"
  grep -qxF "$line" "$file" || printf "%s\n" "$line" >> "$file"
}

add_line_if_missing 'export PATH="/usr/local/go/bin:$HOME/go/bin:$PATH"' "$PROFILE"

go env -w GOMODCACHE="$HOME/go/pkg/mod" GOCACHE="$HOME/go/cache"

log "4. Menginstal Gemini CLI (@google/gemini-cli)"
if need_cmd npm; then
  npm install -g @google/gemini-cli
else
  echo "Peringatan: 'npm' / Node.js belum ditemukan. Pasang Node.js 20+ terlebih dahulu lalu jalankan: npm install -g @google/gemini-cli" >&2
fi

log "Selesai! Verifikasi alat terpasang:"
need_cmd go && go version || true
need_cmd gh && gh --version | head -n 1 || true
need_cmd gemini && echo "gemini CLI: terpasang" || true
