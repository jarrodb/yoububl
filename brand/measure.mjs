// Derive the bubble-o from Geist Bold glyph metrics and emit an outlined wordmark.
import { createRequire } from 'node:module';
import { writeFileSync } from 'node:fs';
const require = createRequire(import.meta.url);
const opentype = require('opentype.js');
const FONT = new URL('./node_modules/geist/dist/fonts/geist-sans/Geist-Bold.ttf', import.meta.url).pathname;
const font = opentype.loadSync(FONT);
const upm = font.unitsPerEm;
const os2 = font.tables.os2;

// Flatten a glyph outline (font units, y-up) into closed polylines.
function polylines(glyph) {
  const out = []; let cur = null, x = 0, y = 0;
  const N = 64;
  for (const c of glyph.path.commands) {
    if (c.type === 'M') { cur = [[c.x, c.y]]; out.push(cur); x = c.x; y = c.y; }
    else if (c.type === 'L') { cur.push([c.x, c.y]); x = c.x; y = c.y; }
    else if (c.type === 'Q') {
      for (let i = 1; i <= N; i++) { const t = i / N, u = 1 - t;
        cur.push([u*u*x + 2*u*t*c.x1 + t*t*c.x, u*u*y + 2*u*t*c.y1 + t*t*c.y]); }
      x = c.x; y = c.y;
    } else if (c.type === 'C') {
      for (let i = 1; i <= N; i++) { const t = i / N, u = 1 - t;
        cur.push([u*u*u*x + 3*u*u*t*c.x1 + 3*u*t*t*c.x2 + t*t*t*c.x, u*u*u*y + 3*u*u*t*c.y1 + 3*u*t*t*c.y2 + t*t*t*c.y]); }
      x = c.x; y = c.y;
    }
  }
  return out;
}
// Note: opentype.js glyph.path is in font units with y-up when taken from glyph.path.
function hits(glyph, axis, v) {
  const xs = [];
  for (const pl of polylines(glyph)) for (let i = 0; i < pl.length; i++) {
    const [ax, ay] = pl[i], [bx, by] = pl[(i + 1) % pl.length];
    if (axis === 'y') { if ((ay - v) * (by - v) < 0) xs.push(ax + (v - ay) * (bx - ax) / (by - ay)); }
    else { if ((ax - v) * (bx - v) < 0) xs.push(ay + (v - ax) * (by - ay) / (bx - ax)); }
  }
  return xs.sort((a, b) => a - b);
}
const g = (ch) => font.charToGlyph(ch);
const O = g('o'), U = g('u'), Y = g('y'), X = g('x');
const ob = O.getBoundingBox(), yb = Y.getBoundingBox(), xb = X.getBoundingBox();
const xh = os2.sxHeight || xb.y2;

// Measurements
const oMidY = (ob.y1 + ob.y2) / 2 + 0.5, oMidX = (ob.x1 + ob.x2) / 2 + 0.5;
const hy = hits(O, 'y', oMidY);            // [outerL, innerL, innerR, outerR]
const vx = hits(O, 'x', oMidX);            // [outerB, innerB, innerT, outerT]
const stemSide = ((hy[1] - hy[0]) + (hy[3] - hy[2])) / 2;
const stemTop = vx[3] - vx[2], stemBot = vx[1] - vx[0];
const uh = hits(U, 'y', xh / 2);
const uStem = uh[1] - uh[0];
const osTop = ob.y2 - xh, osBot = -ob.y1;
const os = (osTop + osBot) / 2;

// Rules
// R1 flat shapes do not overshoot: body spans baseline..x-height exactly.
// R2 remove the o's overshoot on all four sides: width = o ink width - 2*os.
// R3 one stroke: top and bottom take the o's measured bar; sides add 8.7% optical correction (verticals read thinner).
//    The o's own side stem (154.5) leaves a 211 x 306 counter that reads as a phone.
// R4 advance and side bearings are the o's, so kerning against y and u is unchanged.
// R5 outer corner radius R is the one free parameter (RF * body height); inner corners are concentric: rx = R - side, ry = R - bar.
// R6 the tail is solid: an outlined tail needs a base > 2*side/sin(theta), wider than the straight bottom (width - 2R).
//    Tail base = one side stroke, starting where the bottom-left corner arc ends; tip on the y's descender line.
//    TAIL picks the tip: vertical (default), wedge, parallel (to the y's right arm), curved, center, right.
const left = ob.x1 + os, right = ob.x2 - os, bottom = 0, top = xh;
const sB = Number(process.env.SB || (stemTop + stemBot) / 2), sS = Number(process.env.SS || Math.round(sB * 1.087));
const RF = Number(process.env.RF || 0.3);
const R = RF * (top - bottom), rx = Math.max(R - sS, 0), ry = Math.max(R - sB, 0);
const TD = Number(process.env.TD || 1), TX = Number(process.env.TX || 0.5), MODE = process.env.TAIL || 'vertical';
const tipY = yb.y1 * TD, baseW = sS;
const f = (n) => Math.round(n * 10) / 10;
const arc = (r1, r2, sweep, x, y) => (r1 > 0 && r2 > 0) ? `A${f(r1)} ${f(r2)} 0 0 ${sweep} ${f(x)} ${f(y)}` : `L${f(x)} ${f(y)}`;
// y right arm, measured from the y outline: (566, 536) to (360, -51).
const yAngle = Math.atan2(536 + 51, 566 - 360);
const cx = (left + right) / 2;
let A, B, T, tail;
const L = (p) => `L${f(p[0])} ${f(p[1])}`;
if (MODE === 'center') { A = [cx - baseW / 2, 0]; B = [cx + baseW / 2, 0]; T = [cx, tipY]; }
else if (MODE === 'right') { B = [right - R, 0]; A = [right - R - baseW, 0]; T = [right - TX * R, tipY]; }
else {
  A = [left + R, 0]; B = [left + R + baseW, 0];
  if (MODE === 'vertical') T = [A[0], tipY];
  else if (MODE === 'parallel') T = [A[0] + tipY / Math.tan(yAngle), tipY];
  else if (MODE === 'curved') T = [left + 0.2 * R, tipY];
  else T = [left + TX * R, tipY];
}
if (MODE === 'curved') tail = `H${f(B[0])}Q${f(A[0] + 0.35 * baseW)} ${f(tipY * 0.35)} ${f(T[0])} ${f(T[1])}Q${f(A[0] - 0.05 * baseW)} ${f(tipY * 0.45)} ${f(A[0])} 0`;
else tail = `H${f(B[0])}${L(T)}${L(A)}`;
const outer = [
  `M${f(left + R)} ${f(top)}`, `H${f(right - R)}`, arc(R, R, 0, right, top - R),
  `V${f(bottom + R)}`, arc(R, R, 0, right - R, bottom),
  tail, `H${f(left + R)}`,
  arc(R, R, 0, left, bottom + R), `V${f(top - R)}`, arc(R, R, 0, left + R, top), 'Z'
].join('');
const iL = left + sS, iR = right - sS, iT = top - sB, iB = bottom + sB;
const innerPath = [
  `M${f(iL + rx)} ${f(iT)}`, arc(rx, ry, 1, iL, iT - ry), `V${f(iB + ry)}`,
  arc(rx, ry, 1, iL + rx, iB), `H${f(iR - rx)}`, arc(rx, ry, 1, iR, iB + ry), `V${f(iT - ry)}`,
  arc(rx, ry, 1, iR - rx, iT), 'Z'
].join('');

// Lay out "yoububl" with real advances and GPOS kerning, the o slot replaced by the bubble.
const text = 'yoububl';
let pen = 0; const parts = []; let bubbleX = 0;
const glyphs = font.stringToGlyphs(text);
glyphs.forEach((gl, i) => {
  if (i > 0) pen += font.getKerningValue(glyphs[i - 1], gl);
  if (text[i] === 'o') bubbleX = pen;
  else parts.push(gl.getPath(pen, 0, upm).toPathData(2)); // y-down already (opentype getPath flips)
  pen += gl.advanceWidth;
});
const width = pen;
const asc = os2.sTypoAscender, desc = os2.sTypoDescender;

// opentype getPath returns y-down coordinates; bubble paths are y-up: flip them with scale(1,-1).
const bubble = (fill) => `<g transform="translate(${f(bubbleX)} 0) scale(1 -1)"><path fill-rule="evenodd" fill="${fill}" d="${outer}${innerPath}"/></g>`;
const ink = '#0d0d0f', blue = '#006ce2';
const vb = `0 ${-xb.y2 - (asc - xh)} ${f(width)} ${asc - desc}`;
const wordmark = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${vb}" role="img" aria-label="yoububl"><path fill="${ink}" d="${parts.join('')}"/>${bubble(blue)}</svg>`;
const ghostO = O.getPath(bubbleX, 0, upm).toPathData(2);
const guides = (w) => [
  [0, 'baseline'], [-xh, 'x-height'], [-ob.y2, 'o overshoot'], [-ob.y1, 'o overshoot'], [-yb.y1, 'y descender']
].map(([y, n]) => `<line x1="-40" x2="${f(w + 40)}" y1="${f(y)}" y2="${f(y)}" stroke="#e64343" stroke-width="3" vector-effect="non-scaling-stroke"/>`).join('');
const construction = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-40 ${-asc} ${f(width + 80)} ${asc - desc}">${guides(width)}<path fill="${ink}" d="${parts.join('')}"/><path fill="none" stroke="#e64343" stroke-width="1.5" stroke-dasharray="6 4" vector-effect="non-scaling-stroke" d="${ghostO}"/>${bubble(blue)}</svg>`;
const icon = (w) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${f(left - 40)} ${f(-top - 40)} ${f(right - left + 80)} ${f(top - tipY + 80)}" width="${w}"><g transform="scale(1 -1)"><path fill-rule="evenodd" fill="${blue}" d="${outer}${innerPath}"/></g></svg>`;

const m = {
  font: 'Geist Bold 1.3.1', upm, xHeight: xh, capHeight: os2.sCapHeight, typoAscender: asc, typoDescender: desc,
  o: { xMin: ob.x1, xMax: ob.x2, yMin: ob.y1, yMax: ob.y2, advance: O.advanceWidth, lsb: ob.x1, rsb: O.advanceWidth - ob.x2 },
  overshoot: { top: f(osTop), bottom: f(osBot), mean: f(os) },
  stems: { oSide: f(stemSide), oTop: f(stemTop), oBottom: f(stemBot), uStem: f(uStem) },
  yDescender: yb.y1,
  kerning: { yo: font.getKerningValue(g('y'), O), ou: font.getKerningValue(O, U) },
  bubble: { left: f(left), right: f(right), width: f(right - left), height: top - bottom, side: f(sS), bar: f(sB), R: f(R), innerRx: f(rx), innerRy: f(ry), tailTip: [f(T[0]), f(T[1])], tailBase: f(baseW), straightBottom: f(right - left - 2 * R), RF },
  wordmarkAdvance: f(width)
};
writeFileSync(new URL('./metrics.json', import.meta.url), JSON.stringify(m, null, 2));
writeFileSync(new URL('./wordmark.svg', import.meta.url), wordmark);
writeFileSync(new URL('./construction.svg', import.meta.url), construction);
writeFileSync(new URL('./icon.svg', import.meta.url), icon(256));
console.log(JSON.stringify(m, null, 2));
