const path = require('node:path');
const sharp = require('sharp');

const badgeBox = { left: 327, top: 419, width: 172, height: 69 };
const sizes = new Map([
    [32, 'ICON_32.PNG'],
    [64, 'ICON.PNG'],
    [192, 'ICON_192.PNG'],
    [256, 'ICON_256.PNG'],
    [512, 'ICON_512.PNG'],
]);

async function main() {
    const original = process.argv[2] || path.resolve(__dirname, '../../overlay/web/icons/Icon-512.png');
    const dimensions = await sharp(original).metadata();
    if (dimensions.width !== 512 || dimensions.height !== 512) {
        throw new Error('The source FlClash-web icon must be 512 × 512');
    }

    const { left, top, width, height } = badgeBox;
    const pixels = await sharp(original).ensureAlpha().raw().toBuffer();
    const badge = await sharp(path.join(__dirname, 'fnos-badge.svg')).ensureAlpha().raw().toBuffer();
    for (let row = 0; row < height; row++) {
        const start = row * width * 4;
        const destination = ((top + row) * dimensions.width + left) * 4;
        badge.copy(pixels, destination, start, start + width * 4);
    }
    const icon = await sharp(pixels, {
        raw: { width: dimensions.width, height: dimensions.height, channels: 4 },
    }).png().toBuffer();

    await Promise.all(Array.from(sizes, ([size, filename]) => sharp(icon)
        .resize(size, size)
        .png()
        .toFile(path.join(__dirname, filename))));
}

main().catch((error) => {
    console.error(error.message);
    process.exitCode = 1;
});
