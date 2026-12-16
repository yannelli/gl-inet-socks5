# Sign the Auto SOCKS feed

Run these commands from the checkout root with Go 1.23 or later and Python 3.10 or later.

## Create the signing key once

```sh
key="$HOME/.config/autosocks/feed.sec"
mkdir -p "$(dirname "$key")"
go run tools/feed.go keygen "$key"
```

Use an absolute path outside the checkout. `keygen` creates an unencrypted usign private key with mode `0600` and refuses to overwrite a file. Keep a private backup. Reuse the same key for updates so routers can verify each release.

## Build and sign a release

```sh
set -eu
key="$HOME/.config/autosocks/feed.sec"
ipk=$(python3 build.py)
feed=$(mktemp -d)
go run tools/feed.go sign "$ipk" "$key" "$feed"
ls -l "$feed"
```

The output directory must be new or empty. Compare the printed key fingerprint with the previous release. If you have `usign`, verify the signature over the uncompressed index:

```sh
usign -V -p "$feed/autosocks.pub" -m "$feed/Packages" -x "$feed/Packages.sig"
```

Compare `autosocks.pub` with `docs/autosocks.pub` using `cmp`. Publish the five generated files together at the root of the `opkg` branch: the versioned `.ipk`, `Packages`, `Packages.gz`, `Packages.sig` and `autosocks.pub`. Keep previous package files available for routers with cached indexes. The stable feed URL is `https://raw.githubusercontent.com/yannelli/gl-inet-socks5/opkg`.

Attach the same `.ipk` and its `SHA256SUMS` to the source release for manual installation. Verify the public index signature and the package hash from the feed before announcing the update.
