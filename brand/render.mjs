import { createRequire } from 'node:module';
import { readFileSync, writeFileSync } from 'node:fs';
const require = createRequire(import.meta.url);
const { Resvg } = require('@resvg/resvg-js');
const [src, out, w] = process.argv.slice(2);
const svg = readFileSync(src, 'utf8');
writeFileSync(out, new Resvg(svg, { fitTo: { mode: 'width', value: Number(w) }, background: 'white' }).render().asPng());
