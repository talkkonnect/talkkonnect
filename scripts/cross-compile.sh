#!/usr/bin/env bash
set -euo pipefail

# scripts/cross-compile.sh
#
# Cross compile talkkonnect for a Raspberry Pi (3B+ and similar) on a Debian PC.
#
# talkkonnect uses cgo (libopus and OpenAL), so GOARCH alone is not enough. This
# script uses clang/lld with a private sysroot made of signed Debian packages of
# the release the Pi runs. That way the binary never asks for a newer glibc than
# the Pi has, even when this PC runs a newer Debian. No foreign architecture is
# added to the PC's own package system.
#
# libopus is linked statically, so the Pi only needs: apt install libopenal1

usage() {
  cat <<'USAGE'
Usage: scripts/cross-compile.sh [setup | arm64 | armhf | all | clean]

  setup   Install the tools needed on this PC (once, needs root/sudo)
  arm64   Build for 64-bit Raspberry Pi OS (default)
  armhf   Build for 32-bit Raspberry Pi OS (ARMv7: Pi 2 and newer)
  all     Build both
  clean   Remove the cached sysroots

Not sure which one? Run on the Pi:  dpkg --print-architecture

Output: dist/talkkonnect-<arch>

Environment overrides:
  SUITE         Debian release on the Pi: bookworm (default) or trixie.
                A bookworm build also runs on trixie.
  OUTDIR        Output directory (default: dist)
  CROSS_CACHE   Sysroot cache (default: ~/.cache/talkkonnect-cross)
  DEBIAN_MIRROR (default: http://deb.debian.org/debian)
USAGE
}

say() { printf '==> %s\n' "$*"; }
die() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }

REPO_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." >/dev/null 2>&1 && pwd)"
SUITE="${SUITE:-bookworm}"
OUTDIR="${OUTDIR:-${REPO_DIR}/dist}"
CROSS_CACHE="${CROSS_CACHE:-${XDG_CACHE_HOME:-${HOME}/.cache}/talkkonnect-cross}"
DEBIAN_MIRROR="${DEBIAN_MIRROR:-http://deb.debian.org/debian}"
KEYRING=/usr/share/keyrings/debian-archive-keyring.gpg

# Keep in step with scripts/deps/opus.sh
OPUS_VERSION=1.6.1
OPUS_SHA256=6ffcb593207be92584df15b32466ed64bbec99109f007c82205f0194572411a1

# A stale or half-built sysroot is never reused: bump this when its recipe changes.
SYSROOT_REV=1

# libopenal-dev and libopus-dev are for building and testing natively on the PC.
HOST_PACKAGES=(clang lld llvm make curl ca-certificates pkg-config
               debian-archive-keyring libopenal-dev libopus-dev)

PATH="${PATH}:/usr/local/go/bin"

setup() {
  local sudo=()
  [[ $EUID -eq 0 ]] || sudo=(sudo)
  "${sudo[@]}" apt-get update
  "${sudo[@]}" apt-get install -y --no-install-recommends "${HOST_PACKAGES[@]}"
  command -v go >/dev/null || die "Go is not installed, see https://go.dev/dl/"
  say "Setup complete. Now run: scripts/cross-compile.sh arm64"
}

check_tools() {
  local tool
  for tool in go clang ld.lld llvm-ar llvm-ranlib llvm-readelf make curl pkg-config apt-get dpkg-deb; do
    command -v "$tool" >/dev/null || die "'$tool' not found. Run: scripts/cross-compile.sh setup"
  done
  [[ -r $KEYRING ]] || die "$KEYRING not found. Run: scripts/cross-compile.sh setup"
}

select_target() {
  case "$1" in
    arm64)
      TRIPLET=aarch64-linux-gnu
      CPU_FLAGS=
      GO_ENV=(GOARCH=arm64)
      ;;
    armhf)
      TRIPLET=arm-linux-gnueabihf
      CPU_FLAGS="-march=armv7-a -mfpu=neon-vfpv4 -mfloat-abi=hard"
      GO_ENV=(GOARCH=arm GOARM=7)
      ;;
  esac
  case "$SUITE" in
    bookworm) GCC_VERSION=12 ;;
    trixie)   GCC_VERSION=14 ;;
    *) die "Unsupported SUITE '$SUITE' (use bookworm or trixie)" ;;
  esac
  SYSROOT="${CROSS_CACHE}/${SUITE}-$1-opus${OPUS_VERSION}-r${SYSROOT_REV}"
}

compiler() { # sysroot
  echo "clang --target=${TRIPLET} --sysroot=$1${CPU_FLAGS:+ ${CPU_FLAGS}}"
}

# Download and unpack Debian packages using a private apt state, so that the
# signatures are checked but the PC's own apt configuration is not touched.
fetch_debian_packages() { # arch work root
  local arch="$1" apt="$2/apt" root="$3" deb link target
  mkdir -p "$apt"/{state/lists/partial,cache/archives/partial,etc/{apt.conf.d,preferences.d},debs} "$root/usr/lib"
  ln -s usr/lib "$root/lib"
  : > "$apt/status"
  echo "deb [arch=${arch} signed-by=${KEYRING}] ${DEBIAN_MIRROR} ${SUITE} main" > "$apt/etc/sources.list"
  cat > "$apt/apt.conf" <<CONF
Dir::State "$apt/state";
Dir::State::status "$apt/status";
Dir::Cache "$apt/cache";
Dir::Etc "$apt/etc";
APT::Architecture "$arch";
APT::Architectures { "$arch"; };
APT::Sandbox::User "";
Acquire::Languages "none";
CONF
  APT_CONFIG="$apt/apt.conf" apt-get -qq update
  (cd "$apt/debs" && APT_CONFIG="$apt/apt.conf" apt-get -qq download \
    libc6 libc6-dev linux-libc-dev libcrypt1 libgcc-s1 "libgcc-${GCC_VERSION}-dev" \
    libopenal1 libopenal-dev)
  for deb in "$apt"/debs/*.deb; do
    dpkg-deb -x "$deb" "$root"
  done
  # Absolute links would point at the PC's files instead of the sysroot's.
  while IFS= read -r link; do
    target="$(readlink "$link")"
    ln -sfn "$(realpath -m --relative-to="$(dirname "$link")" "${root}${target}")" "$link"
  done < <(find "$root" -type l -lname '/*')
}

build_opus() { # work root
  local work="$1" root="$2" tarball="$1/opus.tar.gz"
  curl -fsSL -o "$tarball" "https://downloads.xiph.org/releases/opus/opus-${OPUS_VERSION}.tar.gz"
  echo "${OPUS_SHA256}  ${tarball}" | sha256sum -c --quiet - || die "Opus checksum mismatch"
  tar -xf "$tarball" -C "$work"
  if ! (
    cd "$work/opus-${OPUS_VERSION}"
    ./configure --host="$TRIPLET" --prefix=/usr --libdir="/usr/lib/${TRIPLET}" \
      --enable-static --disable-shared --with-pic --disable-doc --disable-extra-programs \
      CC="$(compiler "$root")" LDFLAGS=-fuse-ld=lld AR=llvm-ar RANLIB=llvm-ranlib NM=llvm-nm
    make -j"$(nproc)"
    make install DESTDIR="$root"
  ) > "$work/opus.log" 2>&1; then
    tail -n 30 "$work/opus.log" >&2
    die "libopus build failed"
  fi
}

ensure_sysroot() { # arch
  [[ -d $SYSROOT ]] && return
  mkdir -p "$CROSS_CACHE"
  WORK="$(mktemp -d "${CROSS_CACHE}/tmp.XXXXXX")"
  trap 'rm -rf -- "$WORK"' EXIT
  say "Creating ${SUITE} $1 sysroot (first build only)"
  fetch_debian_packages "$1" "$WORK" "$WORK/root"
  say "Building libopus ${OPUS_VERSION} for $1"
  build_opus "$WORK" "$WORK/root"
  mv -T "$WORK/root" "$SYSROOT"
  rm -rf -- "$WORK"
  trap - EXIT
}

build() { # arch
  local out glibc
  select_target "$1"
  ensure_sysroot "$1"
  mkdir -p "$OUTDIR"
  out="$(cd "$OUTDIR" && pwd)/talkkonnect-$1"

  say "Compiling talkkonnect for $1"
  # -no-pie: clang links PIE by default, but Go's default objects are not PIC.
  (
    cd "$REPO_DIR"
    env GOOS=linux "${GO_ENV[@]}" CGO_ENABLED=1 \
      CC="$(compiler "$SYSROOT")" \
      CGO_CFLAGS="-O2 -g" \
      CGO_LDFLAGS="-fuse-ld=lld -no-pie -lm" \
      PKG_CONFIG=pkg-config PKG_CONFIG_PATH= \
      PKG_CONFIG_SYSROOT_DIR="$SYSROOT" \
      PKG_CONFIG_LIBDIR="${SYSROOT}/usr/lib/${TRIPLET}/pkgconfig:${SYSROOT}/usr/share/pkgconfig" \
      go build -trimpath -ldflags '-s -w' -o "$out" ./cmd/talkkonnect
  )

  glibc="$(llvm-readelf -V "$out" | grep -o 'GLIBC_[0-9.]*' | sort -Vu | tail -n1)"
  say "Built ${out} (needs ${glibc/_/ } or newer)"
}

case "${1:-arm64}" in
  setup)       setup ;;
  arm64|armhf) check_tools; build "${1:-arm64}" ;;
  all)         check_tools; build arm64; build armhf ;;
  clean)       rm -rf -- "${CROSS_CACHE:?}"/{bookworm,trixie}-* "${CROSS_CACHE:?}"/tmp.*; say "Removed cached sysroots" ;;
  -h|--help|help) usage ;;
  *)           usage >&2; exit 2 ;;
esac
