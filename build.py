#!/usr/bin/env python3
"""Build a GL-BE3600 opkg archive with root ownership on macOS or Linux."""
import gzip
import io
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parent
PACKAGE = 'gl-sdk4-ui-autosocks'
VERSION = '0.1.0-1'
ARCH = 'aarch64_cortex-a53_neon-vfpv4'


def archive(files):
    stream = io.BytesIO()
    with tarfile.open(fileobj=stream, mode='w', format=tarfile.GNU_FORMAT) as tar:
        for path, (data, permissions) in files.items():
            member = tarfile.TarInfo('./' + path)
            member.size = len(data)
            member.mode = permissions
            tar.addfile(member, io.BytesIO(data))
    return gzip.compress(stream.getvalue(), mtime=0)


with tempfile.TemporaryDirectory() as tmp:
    binary = Path(tmp) / 'autosocks'
    subprocess.run(['go', 'build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', binary, '.'],
                   cwd=ROOT, env=dict(os.environ, GOOS='linux', GOARCH='arm64', CGO_ENABLED='0'),
                   timeout=150, check=True)
    files = {
        'usr/bin/autosocks': (binary.read_bytes(), 0o755),
        'etc/init.d/autosocks': ((ROOT / 'autosocks.init').read_bytes(), 0o755),
        'etc/config/autosocks': ((ROOT / 'autosocks.config').read_bytes(), 0o600),
        'usr/lib/oui-httpd/rpc/autosocks': ((ROOT / 'rpc.lua').read_bytes(), 0o644),
        'usr/share/oui/menu.d/autosocks.json': ((ROOT / 'menu.json').read_bytes(), 0o644),
        f'www/views/{PACKAGE}.common.js.gz': (gzip.compress((ROOT / 'view.js').read_bytes(), mtime=0), 0o644),
        f'www/i18n/{PACKAGE}.en.json': ((ROOT / 'en.json').read_bytes(), 0o644),
    }
    data = archive(files)

metadata = f'''Package: {PACKAGE}
Version: {VERSION}
Architecture: {ARCH}
Section: net
Depends: curl, ca-bundle, ip-full, ubus, libuci-lua, lua-cjson, nftables-json, wireguard-tools
Installed-Size: {sum(len(f[0]) for f in files.values())}
Maintainer: Ryan Yannelli
Source: https://github.com/yannelli/gl-inet-socks5
License: MIT
Description: Automatic uplink SOCKS5 routing for GL.iNet BE3600 firmware 4.10.3
'''
control = archive({
    'control': (metadata.encode(), 0o644),
    'conffiles': (b'/etc/config/autosocks\n', 0o644),
    'postinst': (b'''#!/bin/sh
[ -z "$IPKG_INSTROOT" ] || exit 0
/etc/init.d/autosocks enable && /etc/init.d/autosocks restart
''', 0o755),
    'prerm': (b'''#!/bin/sh
[ -z "$IPKG_INSTROOT" ] || exit 0
/etc/init.d/autosocks stop && /etc/init.d/autosocks disable
''', 0o755),
})
out = ROOT / f'{PACKAGE}_{VERSION}_{ARCH}.ipk'
out.write_bytes(archive({'debian-binary': (b'2.0\n', 0o644), 'data.tar.gz': (data, 0o644),
                         'control.tar.gz': (control, 0o644)}))
print(out)
