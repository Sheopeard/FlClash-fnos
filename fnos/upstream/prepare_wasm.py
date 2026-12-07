#!/usr/bin/env python3
"""Build both FlClash renderers from a prepared FlClash-web 0.9.5 checkout."""

import argparse
from pathlib import Path
import shutil
import subprocess

from prepare import apply_fnos_branding


PREFIX = '/app/flclash-web/'
LOADER = '''_flutter.loader.load({
  config: { canvasKitBaseUrl: new URL("canvaskit/", document.baseURI).href }
});'''


def replace_checked(text, old, new, name, count=1):
    if text.count(new) == count:
        return text
    if text.count(old) == count:
        return text.replace(old, new)
    raise RuntimeError(f'Unexpected source in {name}: {old}')


def prepare_bridge(source):
    bridge = source / 'plugins/rust_api/lib/js_bridge.dart'
    text = bridge.read_text(encoding='utf-8')
    text = replace_checked(text, '''@JS('window.location.protocol')
external JSString get _jsLocationProtocol;''', '''@JS('document.baseURI')
external JSString get _jsBaseUri;''', bridge)
    text = replace_checked(text, '''  static String get wsProtocol =>
      _jsLocationProtocol.toDart == 'https:' ? 'wss:' : 'ws:';

  static String get host => _jsLocationHost.toDart;

  static String wsUrl(String path) {
    final normalized = path.startsWith('/') ? path : '/$path';
    return '$wsProtocol//$host$normalized';
  }''', '''  static String get host => _jsLocationHost.toDart;

  static Uri _endpoint(String path) => Uri.parse(_jsBaseUri.toDart).resolve(
        path.startsWith('/') ? path.substring(1) : path,
      );

  static String wsUrl(String path) {
    final url = _endpoint(path);
    return url.replace(scheme: url.scheme == 'https' ? 'wss' : 'ws').toString();
  }''', bridge)
    bridge_start, bridge_end = text.split('  static void openUrl(String url) {', 1)
    open_url, request_methods = bridge_end.split('  static Future<Map<String, dynamic>> asyncJsonRequest(', 1)
    request_methods = replace_checked(request_methods, 'url.toJS', '_endpoint(url).toString().toJS', bridge, count=3)
    text = (bridge_start + '  static void openUrl(String url) {' + open_url +
            '  static Future<Map<String, dynamic>> asyncJsonRequest(' + request_methods)
    bridge.write_text(text, encoding='utf-8')


def prepare_html(source):
    index = source / 'web/index.html'
    text = index.read_text(encoding='utf-8')
    for api in ('stat', 'read'):
        text = replace_checked(text, f"'/api/fs/{api}?", f"'api/fs/{api}?", index)
    text = replace_checked(text, '<link rel="manifest" href="manifest.json">',
                           '<link rel="manifest" href="manifest.json" crossorigin="use-credentials">', index)
    text = replace_checked(text, '''      const loader = document.getElementById('flclash-loader');
      if (loader) {
        loader.style.opacity = '0';
        setTimeout(() => loader.remove(), 300);
      }''', "      document.getElementById('flclash-loader')?.remove();", index)
    index.write_text(text, encoding='utf-8')
    (source / 'web/flutter_bootstrap.js').write_text(
        '{{flutter_js}}\n{{flutter_build_config}}\n' + LOADER + '\n', encoding='utf-8',
    )


def prepare_fonts(source, fonts):
    for name in ('FlClashHan-Regular.woff2', 'FlClashHan-Semibold.woff2', 'FlClashHan-OFL.txt'):
        shutil.copyfile(fonts / name, source / 'assets/fonts' / name)

    pubspec = source / 'pubspec.yaml'
    text = replace_checked(pubspec.read_text(encoding='utf-8'), '    - family: JetBrainsMono\n', '''    - family: FlClash Han SC
      fonts:
        - asset: assets/fonts/FlClashHan-Regular.woff2
          weight: 400
        - asset: assets/fonts/FlClashHan-Semibold.woff2
          weight: 600
    - family: JetBrainsMono
''', pubspec)
    pubspec.write_text(text, encoding='utf-8')

    theme = source / 'lib/manager/theme_manager.dart'
    text = replace_checked(theme.read_text(encoding='utf-8'), '''    fontFamilyFallback: appFontFamilyFallback(
      platform: defaultTargetPlatform,
      locales: locales,
      fontFamily: fontFamily,
    ),''', '''    fontFamilyFallback: [
      ...appFontFamilyFallback(
        platform: defaultTargetPlatform,
        locales: locales,
        fontFamily: fontFamily,
      ),
      if (locales.first.languageCode == 'zh' &&
          locales.first.scriptCode != 'Hant' &&
          !const {'TW', 'HK', 'MO'}.contains(locales.first.countryCode))
        'FlClash Han SC',
    ],''', theme)
    theme.write_text(text, encoding='utf-8')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('source', type=Path, help='FlClash checkout with the upstream prepare_web.py patches and SQLite asset')
    parser.add_argument('destination', type=Path, help='New directory for the fnOS assets')
    parser.add_argument('--han-fonts', type=Path, required=True, help='Output directory from prepare_han_font.py')
    parser.add_argument('--flutter', default='flutter')
    args = parser.parse_args()
    source = args.source.resolve()
    destination = args.destination.resolve()
    if destination.exists():
        parser.error('destination already exists')
    prepare_bridge(source)
    prepare_html(source)
    prepare_fonts(source, args.han_fonts)
    subprocess.run((args.flutter, 'build', 'web', '--wasm', '--release',
                    '--no-tree-shake-icons', '--no-web-resources-cdn',
                    '--pwa-strategy=none', f'--base-href={PREFIX}',
                    '--dart-define=APP_ENV=stable', '--build-name=0.9.5'), cwd=source, check=True)

    output = source / 'build/web'
    required = ('main.dart.js', 'main.dart.wasm', 'main.dart.mjs', 'sqlite3.wasm',
                'canvaskit/skwasm.wasm', 'canvaskit/chromium/canvaskit.wasm')
    for name in required:
        if not (output / name).is_file():
            raise RuntimeError(f'Missing build output: {name}')
    shutil.copytree(output, destination)
    names = ('index.html', 'manifest.json')
    assets = {name: (destination / name).read_bytes() for name in names}
    apply_fnos_branding(assets)
    for name, data in assets.items():
        (destination / name).write_bytes(data)
    print(f'Prepared Wasm and JavaScript assets in {destination}')


if __name__ == '__main__':
    main()
