#!/usr/bin/env python3
"""Subset the pinned Noto Sans SC font to the app's Chinese translations."""

import argparse
import json
from pathlib import Path

from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont

from prepare import download


BASE_URL = 'https://raw.githubusercontent.com/google/fonts/2894aab31764f10f29c421bdfd2340d3b382d384/ofl/notosanssc'
FONT_SHA = 'a3041811a78c361b1de50f953c805e0244951c21c5bd412f7232ef0d899af0da'
LICENSE_SHA = '1c05c68c34f9708415aada51f17e1b0092d2cea709bf4a94cd38114f9e73d7d9'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('translations', type=Path, help='Path to arb/intl_zh.arb in the pinned FlClash source')
    parser.add_argument('destination', type=Path)
    parser.add_argument('--cache', type=Path, default=Path(__file__).resolve().parent / 'cache')
    options = parser.parse_args()
    source = options.cache / 'NotoSansSC.ttf'
    download(BASE_URL + '/NotoSansSC%5Bwght%5D.ttf', source, FONT_SHA)
    license_file = options.destination / 'FlClashHan-OFL.txt'
    download(BASE_URL + '/OFL.txt', license_file, LICENSE_SHA)

    translations = json.loads(options.translations.read_text(encoding='utf-8'))
    codepoints = {ord(character) for key, text in translations.items()
                  if not key.startswith('@') and isinstance(text, str) for character in text
                  if 0x2E80 <= ord(character) <= 0x9FFF or 0xFF00 <= ord(character) <= 0xFFEF}

    for weight, style in ((400, 'Regular'), (600, 'Semibold')):
        with TTFont(source) as variable:
            font = instantiateVariableFont(variable, {'wght': weight}, inplace=True)
            settings = subset.Options()
            settings.name_IDs = ['*']
            subsetter = subset.Subsetter(options=settings)
            subsetter.populate(unicodes=codepoints)
            subsetter.subset(font)
            for name_id, value in {1: 'FlClash Han SC', 2: style, 3: f'FlClashHan-{style}',
                                   4: f'FlClash Han SC {style}', 6: f'FlClashHan-{style}',
                                   16: 'FlClash Han SC', 17: style}.items():
                font['name'].removeNames(nameID=name_id)
                font['name'].setName(value, name_id, 3, 1, 0x409)
            font.flavor = 'woff2'
            font.save(options.destination / f'FlClashHan-{style}.woff2')


if __name__ == '__main__':
    main()
