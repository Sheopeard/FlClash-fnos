import argparse
import hashlib
import json
import mmap
from pathlib import Path, PurePosixPath
import re
import shutil
import struct
import tarfile
import time
from urllib.error import URLError
from urllib.request import Request, urlopen


VERSION = '0.9.5'
REPOSITORY = 'https://github.com/libzonda/FlClash-web'
ASSETS = {
    'amd64': (
        'b148961ed3d3d81b936e010dd1c67069e004c69f6fe4907b553d266f3d88b106',
        '4176f2a47c85485571751ade6d28fe261f4e5c336fc469ec3474ff614bb5c6d4',
    ),
    'arm64': (
        '24ac2a55126d4fe7882a3ca0b22399af977a335f53e44cdc2faefe8dbd7a0920',
        'f7f5e0790839c59ce461e38034f2cb4dd701406432229c6188ee3a49838e2e72',
    ),
}
LICENSE_SHA256 = '3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986'
LICENSE_SOURCES = {
    'FlClash-web-LICENSE.txt': 'libzonda/FlClash-web/316ac867ce4aa88866ca40c0e220660ac6af2d9c',
    'FlClash-LICENSE.txt': 'concord-net/FlClash/deba70d80d2af509171f9c6465de9d14719f0399',
    'Clash.Meta-LICENSE.txt': 'chen08209/Clash.Meta/fea29264f541cba170bb8b7dda84697aa1dbcc3b',
}
EMBED_ROOT = b'web_dist/'
EMBED_FILE = struct.Struct('<QQQQ16s')
ELF_SEGMENT = struct.Struct('<IIQQQQQQ')
BASE_HREF = b'<base href="/">'
MANIFEST_LINK = b'<link rel="manifest" href="manifest.json">'
FLUTTER_LOADER = re.compile(rb'_flutter\.loader\.load\(\{\s*serviceWorkerSettings: \{.*?\n\}\);', re.DOTALL)
ROOT_ENDPOINT = re.compile(rb'(?<=["\'])(?:/api/(?:fs/|http-proxy)|//?ws/core)')
ART_DIR = Path(__file__).resolve().parents[1] / 'art'


def checksum(path):
    with path.open('rb') as source:
        return hashlib.file_digest(source, 'sha256').hexdigest()


def download(url, destination, expected=None):
    if destination.is_file() and (expected is None or checksum(destination) == expected):
        return
    destination.parent.mkdir(parents=True, exist_ok=True)
    temporary = destination.with_suffix(destination.suffix + '.part')
    for attempt in range(3):
        try:
            request = Request(url, headers={'User-Agent': 'FlClash-fnOS-build'})
            with urlopen(request, timeout=45) as source, temporary.open('wb') as target:
                shutil.copyfileobj(source, target, 1024 * 1024)
            if expected and checksum(temporary) != expected:
                raise RuntimeError(f'SHA-256 mismatch for {destination.name}')
            temporary.replace(destination)
            return
        except (OSError, URLError):
            if attempt == 2:
                raise
            time.sleep(attempt + 1)
        finally:
            temporary.unlink(missing_ok=True)


def obtain_binary(cache, architecture):
    binary_name = f'FlClash-web-{VERSION}-linux-{architecture}'
    binary = cache / binary_name
    archive_hash, binary_hash = ASSETS[architecture]
    if binary.is_file() and checksum(binary) == binary_hash:
        return binary

    archive = cache / f'{binary_name}.tar.gz'
    download(f'{REPOSITORY}/releases/download/v{VERSION}/{archive.name}', archive, archive_hash)
    temporary = cache / f'{binary_name}.part'
    try:
        with tarfile.open(archive, 'r:gz') as package:
            member = package.getmember(binary_name)
            if not member.isfile():
                raise RuntimeError(f'{binary_name} is not a regular archive entry')
            with package.extractfile(member) as source, temporary.open('wb') as target:
                shutil.copyfileobj(source, target, 1024 * 1024)
        if checksum(temporary) != binary_hash:
            raise RuntimeError(f'SHA-256 mismatch for {binary_name}')
        temporary.replace(binary)
    finally:
        temporary.unlink(missing_ok=True)
    return binary


def obtain_license_texts(cache):
    for name, revision in LICENSE_SOURCES.items():
        download(f'https://raw.githubusercontent.com/{revision}/LICENSE', cache / 'licenses' / name, LICENSE_SHA256)


def elf_load_segments(binary):
    if binary[:6] != b'\x7fELF\x02\x01':
        raise RuntimeError('Expected a little-endian ELF64 executable')
    program_header = struct.unpack_from('<Q', binary, 32)[0]
    entry_size, entries = struct.unpack_from('<HH', binary, 54)
    if entry_size != ELF_SEGMENT.size:
        raise RuntimeError('Unsupported ELF program header size')
    segments = []
    for index in range(entries):
        kind, _, offset, address, _, length, _, _ = ELF_SEGMENT.unpack_from(
            binary, program_header + index * entry_size,
        )
        if kind == 1:
            segments.append((offset, address, length))
    return segments


def elf_address(segments, offset):
    for start, address, length in segments:
        if start <= offset < start + length:
            return address + offset - start
    return None


def embed_bytes(binary, segments, address, size):
    for offset, start, length in segments:
        if start <= address and address + size <= start + length:
            begin = offset + address - start
            return binary[begin:begin + size]
    return b''


def find_embed_root(binary, segments):
    tables = set()
    for match in re.finditer(re.escape(EMBED_ROOT), binary):
        address = elf_address(segments, match.start())
        if address is None:
            continue
        record = EMBED_FILE.pack(address, len(EMBED_ROOT), 0, 0, b'\x00' * 16)
        for table in re.finditer(re.escape(record), binary):
            tables.add(table.start())
    if len(tables) != 1:
        raise RuntimeError('Unable to locate the unique embedded web_dist directory')
    return tables.pop()


def read_web_assets(executable):
    assets = {}
    with executable.open('rb') as source, mmap.mmap(source.fileno(), 0, access=mmap.ACCESS_READ) as binary:
        segments = elf_load_segments(binary)
        position = find_embed_root(binary, segments) + EMBED_FILE.size
        while position + EMBED_FILE.size <= len(binary):
            name_address, name_size, data_address, data_size, _ = EMBED_FILE.unpack_from(binary, position)
            if not 0 < name_size < 4096:
                break
            name = embed_bytes(binary, segments, name_address, name_size)
            if not name.startswith(EMBED_ROOT):
                break
            position += EMBED_FILE.size
            if name.endswith(b'/'):
                continue
            relative = PurePosixPath(name[len(EMBED_ROOT):].decode('utf-8'))
            if relative.is_absolute() or '..' in relative.parts or '\\' in relative.as_posix():
                raise RuntimeError(f'Invalid embedded asset path: {relative}')
            data = embed_bytes(binary, segments, data_address, data_size)
            if len(data) != data_size or relative.as_posix() in assets:
                raise RuntimeError(f'Invalid embedded asset: {relative}')
            assets[relative.as_posix()] = data

    required = {
        'index.html', 'flutter_bootstrap.js', 'main.dart.js', 'sqlite3.wasm',
        'canvaskit/canvaskit.js', 'canvaskit/canvaskit.wasm', 'assets/NOTICES',
        'assets/assets/data/ASN.mmdb', 'assets/assets/data/GEOIP.dat',
        'assets/assets/data/GEOIP.metadb', 'assets/assets/data/GEOSITE.dat',
    }
    if missing := required - assets.keys():
        raise RuntimeError(f'Upstream web assets missing: {", ".join(sorted(missing))}')
    return assets


def patch_assets(assets, prefix):
    if not re.fullmatch(r'/app/[a-zA-Z0-9-]+', prefix):
        raise ValueError('The prefix must be a fnOS app route such as /app/flclash-web')
    prefix = prefix.encode('ascii')
    path = prefix + b'/'

    index = assets['index.html']
    if index.count(BASE_HREF) != 1:
        raise RuntimeError('Unexpected Flutter base href')
    if index.count(MANIFEST_LINK) != 1:
        raise RuntimeError('Unexpected Flutter manifest link')
    index = index.replace(BASE_HREF, b'<base href="' + path + b'">')
    assets['index.html'] = index.replace(
        MANIFEST_LINK, b'<link rel="manifest" href="manifest.json" crossorigin="use-credentials">'
    )

    for name in ('index.html', 'main.dart.js'):
        assets[name], count = ROOT_ENDPOINT.subn(
            lambda match: prefix + b'/' + match.group().lstrip(b'/'), assets[name],
        )
        if count != {'index.html': 2, 'main.dart.js': 11}[name]:
            raise RuntimeError(f'Unexpected endpoint count in {name}: {count}')

    loader = b'''_flutter.loader.load({
  config: { canvasKitBaseUrl: new URL("canvaskit/", document.baseURI).href }
});'''
    assets['flutter_bootstrap.js'], count = FLUTTER_LOADER.subn(loader, assets['flutter_bootstrap.js'])
    if count != 1:
        raise RuntimeError('Unexpected Flutter loader configuration')


def apply_fnos_branding(assets):
    index = assets['index.html'].replace(b'FlClash-web', b'FlClash')
    for icon in (b'favicon.ico', b'favicon.png', b'icons/Icon-192.png'):
        index = index.replace(b'href="' + icon + b'"', b'href="' + icon + b'?fnos"')
    assets['index.html'] = index

    small_icon = (ART_DIR / 'ICON_32.PNG').read_bytes()
    assets['favicon.png'] = small_icon
    # ICO header and directory entry for one embedded 32-bit PNG.
    assets['favicon.ico'] = struct.pack('<HHHBBBBHHII', 0, 1, 1, 32, 32, 0, 0, 1, 32, len(small_icon), 22) + small_icon
    assets['icons/Icon-192.png'] = (ART_DIR / 'ICON_192.PNG').read_bytes()
    assets['icons/Icon-512.png'] = (ART_DIR / 'ICON_512.PNG').read_bytes()
    assets['icon.png'] = assets['icons/Icon-512.png']

    manifest = json.loads(assets['manifest.json'])
    manifest['name'] = manifest['short_name'] = 'FlClash'
    manifest['description'] = 'FlClash for fnOS'
    for icon in manifest['icons']:
        if icon['src'] == 'favicon.png':
            icon['sizes'] = '32x32'
        icon['src'] += '?fnos'
    assets['manifest.json'] = (json.dumps(manifest, indent=4) + '\n').encode('utf-8')


def main():
    parser = argparse.ArgumentParser(description='Prepare the pinned FlClash-web assets for fnOS.')
    parser.add_argument('--arch', choices=ASSETS, default='amd64')
    parser.add_argument('--prefix', default='/app/flclash-web')
    parser.add_argument('--cache', type=Path, default=Path(__file__).resolve().parent / 'cache')
    parser.add_argument('--web-dir', type=Path)
    options = parser.parse_args()

    executable = obtain_binary(options.cache, options.arch)
    obtain_license_texts(options.cache)
    assets = read_web_assets(executable)
    patch_assets(assets, options.prefix)
    apply_fnos_branding(assets)

    web_dir = options.web_dir or options.cache / 'web'
    for name, data in assets.items():
        destination = web_dir / name
        destination.parent.mkdir(parents=True, exist_ok=True)
        destination.write_bytes(data)
    print(f'Prepared {len(assets)} verified FlClash-web {VERSION} assets in {web_dir.resolve()}')


if __name__ == '__main__':
    main()
