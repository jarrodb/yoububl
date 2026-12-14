// Writes the favicon and app icons into web/public from icon.svg.
// Favicon: the blue bubble with a white b on transparent. App icon: a white bubble with a blue b on blue.
import { createRequire } from 'node:module';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
const require = createRequire(import.meta.url);
const { Resvg } = require('@resvg/resvg-js');

const out = new URL('../web/public/', import.meta.url);
mkdirSync(out, { recursive: true });

const icon = readFileSync(new URL('icon.svg', import.meta.url), 'utf8');
const viewBox = icon.match(/viewBox="([^"]+)"/)[1];
const [, , vw, vh] = viewBox.split(' ').map(Number);
const body = icon.match(/<g[\s\S]*<\/g>/)[0];
const blue = '#006ce2';

// Bubble height is 600 of 1024 so the shape stays inside the maskable safe circle (819).
function appIcon(size) {
  const h = 600;
  const w = (h * vw) / vh;
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024" width="${size}" height="${size}">` +
    `<rect width="1024" height="1024" fill="${blue}"/>` +
    `<svg x="${(1024 - w) / 2}" y="${(1024 - h) / 2}" width="${w}" height="${h}" viewBox="${viewBox}">` +
    body.replace(/fill="(#006ce2|#ffffff)"/g, (_, c) => `fill="${c === blue ? '#ffffff' : blue}"`) + '</svg></svg>';
}

// Square favicon canvas with the bubble centered.
function favicon() {
  const side = Math.max(vw, vh);
  const [x, y] = viewBox.split(' ').map(Number);
  const box = `${x - (side - vw) / 2} ${y - (side - vh) / 2} ${side} ${side}`;
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${box}">${body}</svg>\n`;
}

const png = (svg, w) => new Resvg(svg, { fitTo: { mode: 'width', value: w } }).render().asPng();

// ICO with embedded PNG images (supported by every current browser).
function ico(images) {
  const head = Buffer.alloc(6 + 16 * images.length);
  head.writeUInt16LE(0, 0);
  head.writeUInt16LE(1, 2);
  head.writeUInt16LE(images.length, 4);
  let offset = head.length;
  images.forEach(({ size, data }, i) => {
    const e = 6 + 16 * i;
    head.writeUInt8(size >= 256 ? 0 : size, e);
    head.writeUInt8(size >= 256 ? 0 : size, e + 1);
    head.writeUInt16LE(1, e + 4);
    head.writeUInt16LE(32, e + 6);
    head.writeUInt32LE(data.length, e + 8);
    head.writeUInt32LE(offset, e + 12);
    offset += data.length;
  });
  return Buffer.concat([head, ...images.map((i) => i.data)]);
}

const fav = favicon();
writeFileSync(new URL('favicon.svg', out), fav);
writeFileSync(new URL('favicon.ico', out), ico([16, 32, 48].map((size) => ({ size, data: png(fav, size) }))));
writeFileSync(new URL('apple-touch-icon.png', out), png(appIcon(180), 180));
for (const size of [192, 512]) writeFileSync(new URL(`icon-${size}.png`, out), png(appIcon(size), size));
writeFileSync(new URL('site.webmanifest', out), JSON.stringify({
  name: 'yoububl',
  short_name: 'yoububl',
  start_url: '/',
  display: 'standalone',
  background_color: '#ffffff',
  theme_color: blue,
  icons: [
    { src: '/icon-192.png', sizes: '192x192', type: 'image/png' },
    { src: '/icon-512.png', sizes: '512x512', type: 'image/png' },
    { src: '/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
  ],
}, null, 2) + '\n');
