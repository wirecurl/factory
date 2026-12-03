#!/bin/sh
# Installs a Factory server on this machine, or updates it.
#
#   curl -fsSL https://github.com/wirecurl/factory/releases/latest/download/install.sh \
#     | sudo sh -s -- --domain factory.example.com
#
# Everything after "--" goes to "factory install" (see its --help); an
# update keeps the flags of the last install, so it needs none. A fresh
# install without flags asks for the domain.
#
# On a fresh machine it also installs Docker and gVisor. Settings, as
# environment variables:
#   FACTORY_DOMAIN   domain of the interface, instead of asking; "none" for
#                    none (then use it through an SSH tunnel)
#   FACTORY_VERSION  release to install, e.g. v0.2.0 (default: the latest)
#   FACTORY_BINARY   a factory binary on this machine to install instead of
#                    downloading one
#   FACTORY_REPO     GitHub repository of the releases (default wirecurl/factory)
#   GITHUB_TOKEN     a token that may read the repository, if it is private
#   FACTORY_GVISOR   "no" to skip gVisor, "yes" to install it also on an
#                    existing server (restarts Docker, so its sandboxes stop)
#   FACTORY_SANDBOX_DOCKER  "no" to give sandboxes no Docker of their own
#   FACTORY_ZRAM     "no" to set up no compressed swap in memory on a
#                    machine without swap
set -eu

REPO=${FACTORY_REPO:-wirecurl/factory}
VERSION=${FACTORY_VERSION:-latest}
ASSET=factory-linux-amd64

say() { printf '\033[1m%s\033[0m\n' "$*"; }
die() { printf 'install: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || die "run as root, e.g. with sudo"
[ "$(uname -s)" = Linux ] || die "Factory runs on Linux"
case "$(uname -m)" in
x86_64 | amd64) ;;
*) die "Factory is built for x86-64, not $(uname -m)" ;;
esac
command -v curl >/dev/null || die "curl is needed"
command -v systemctl >/dev/null || die "systemd is needed"

fresh=yes
[ -e /usr/local/bin/factory ] && fresh=no

# The domain: asked on a fresh install without flags, so that the
# interface has HTTPS from the start.
public_ip() {
	ip -4 route get 1.1.1.1 2>/dev/null | awk '{ for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit } }' |
		grep -vE '^(10\.|127\.|192\.168\.|172\.(1[6-9]|2[0-9]|3[01])\.|100\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])\.)' || true
}
domain=${FACTORY_DOMAIN:-}
if [ "$fresh" = yes ] && [ $# = 0 ] && [ -z "$domain" ] && (: </dev/tty) 2>/dev/null; then
	ip=$(public_ip)
	suggest=${ip:+$ip.sslip.io}
	echo
	echo "Which domain should the interface have? Factory gets a Let's Encrypt certificate"
	echo "for it and serves HTTPS on ports 443 and 80; its DNS must point at this machine."
	[ -n "$suggest" ] && echo "Enter takes $suggest, which needs no DNS of your own."
	echo "\"none\" uses the interface through an SSH tunnel; a domain can be set later too."
	printf 'Domain%s: ' "${suggest:+ [$suggest]}"
	read -r domain </dev/tty || domain=
	[ -z "$domain" ] && domain=${suggest:-none}
fi
case "$domain" in
"" | none) ;;
*) set -- --domain "$domain" "$@" ;;
esac

# Docker.
if ! command -v docker >/dev/null; then
	say "Installing Docker"
	curl -fsSL https://get.docker.com | sh
fi
systemctl enable --now docker >/dev/null 2>&1 || true
docker info >/dev/null 2>&1 || die "Docker does not run; see systemctl status docker"
command -v iptables >/dev/null || say "note: iptables is missing; sandboxes get no firewall without it"

# gVisor, for stronger isolation of the sandboxes. Registering it restarts
# Docker, so on a running server only when asked.
gvisor=${FACTORY_GVISOR:-$fresh}
if [ "$gvisor" = yes ] && ! docker info --format '{{json .Runtimes}}' | grep -q runsc; then
	if command -v apt-get >/dev/null; then
		say "Installing gVisor"
		apt-get install -y -q ca-certificates gnupg >/dev/null
		curl -fsSL https://gvisor.dev/archive.key | gpg --batch --yes --dearmor -o /usr/share/keyrings/gvisor-archive-keyring.gpg
		echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/gvisor-archive-keyring.gpg] https://storage.googleapis.com/gvisor/releases release main" \
			>/etc/apt/sources.list.d/gvisor.list
		apt-get update -q >/dev/null
		apt-get install -y -q runsc >/dev/null
		runsc install
		systemctl restart docker
	else
		say "note: gVisor is installed only on Debian and Ubuntu here; see https://gvisor.dev/docs/user_guide/install/"
	fi
fi

# Docker inside the sandboxes, for a repository's Compose services: gVisor
# with raw sockets, registered as a runtime of its own. Factory locks each
# such sandbox's network port with nftables. Docker loads new runtimes on
# reload, so running sandboxes go on.
if [ "${FACTORY_SANDBOX_DOCKER:-yes}" = yes ] && command -v runsc >/dev/null &&
	! docker info --format '{{json .Runtimes}}' | grep -q '"runsc-docker"'; then
	if ! command -v nft >/dev/null && command -v apt-get >/dev/null; then
		apt-get install -y -q nftables >/dev/null
	fi
	if command -v nft >/dev/null; then
		say "Registering gVisor with raw sockets, for Docker inside sandboxes"
		runsc install --runtime=runsc-docker -- --net-raw
		systemctl reload docker
	else
		say "note: nftables (nft) is missing, so sandboxes get no Docker of their own"
	fi
fi

# Compressed swap in memory (zram), when the machine has no swap: a
# sandbox that briefly needs more than it has is slowed down rather than
# ended by the kernel. Memory of programs under development compresses
# well, so it costs a little CPU and no disk.
if [ "${FACTORY_ZRAM:-yes}" = yes ] && [ -z "$(swapon --noheadings 2>/dev/null)" ] && command -v apt-get >/dev/null; then
	say "Setting up compressed swap in memory (zram)"
	if apt-get install -y -q zram-tools >/dev/null 2>&1; then
		printf 'ALGO=zstd\nPERCENT=50\nPRIORITY=100\n' >/etc/default/zramswap
		# With swap in memory, the kernel should move idle pages there early.
		printf 'vm.swappiness=100\n' >/etc/sysctl.d/90-factory-zram.conf
		sysctl -q -p /etc/sysctl.d/90-factory-zram.conf || true
		systemctl enable -q zramswap 2>/dev/null || true
		systemctl restart zramswap || say "note: zram did not start; sandboxes that run out of memory are ended"
	else
		say "note: zram-tools could not be installed; sandboxes that run out of memory are ended"
	fi
fi

# The binary.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [ -n "${FACTORY_BINARY:-}" ]; then
	cp "$FACTORY_BINARY" "$tmp/factory"
else
	say "Downloading Factory ($VERSION)"
	if [ -n "${GITHUB_TOKEN:-}" ]; then
		# A private repository: through the API, which wants asset ids.
		if [ "$VERSION" = latest ]; then rel=latest; else rel="tags/$VERSION"; fi
		curl -fsSL -H "Authorization: Bearer $GITHUB_TOKEN" -H "Accept: application/vnd.github+json" \
			"https://api.github.com/repos/$REPO/releases/$rel" -o "$tmp/release.json" ||
			die "no release $VERSION in $REPO, or the token may not read it"
		asset_url() {
			tr ',{}' '\n\n\n' <"$tmp/release.json" | tr -d ' "' | awk -F: -v want="$1" '
				$1 == "url" && $0 ~ /\/releases\/assets\// { url = substr($0, 5) }
				$1 == "name" && $2 == want { print url; exit }'
		}
		get() {
			url=$(asset_url "$1")
			[ -n "$url" ] || die "the release has no $1"
			curl -fsSL -H "Authorization: Bearer $GITHUB_TOKEN" -H "Accept: application/octet-stream" "$url" -o "$2"
		}
	else
		if [ "$VERSION" = latest ]; then
			base="https://github.com/$REPO/releases/latest/download"
		else
			base="https://github.com/$REPO/releases/download/$VERSION"
		fi
		get() { curl -fsSL "$base/$1" -o "$2" || die "cannot download $base/$1"; }
	fi
	get SHA256SUMS "$tmp/SHA256SUMS"
	get "$ASSET" "$tmp/$ASSET"
	(cd "$tmp" && grep " $ASSET\$" SHA256SUMS | sha256sum -c --quiet) || die "the download's checksum is wrong"
	mv "$tmp/$ASSET" "$tmp/factory"
fi
chmod 755 "$tmp/factory"


if [ "$fresh" = no ]; then
	say "Updating Factory $(/usr/local/bin/factory version 2>/dev/null || echo '?') to $("$tmp/factory" version)"
else
	say "Installing Factory $("$tmp/factory" version)"
fi
"$tmp/factory" install "$@"
