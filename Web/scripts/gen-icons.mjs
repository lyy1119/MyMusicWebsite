/**
 * 生成 PWA 图标（纯 Node，无第三方依赖）。
 * 用法：node scripts/gen-icons.mjs
 * 产出：public/icons/icon-192.png、icon-512.png、icon-maskable-512.png
 *
 * 设计：深紫渐变圆角底 + 白色 ♫（双八分音符），按 4x 超采样做抗锯齿。
 */
import { deflateSync } from 'node:zlib';
import { writeFileSync, mkdirSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const OUT_DIR = resolve(dirname(fileURLToPath(import.meta.url)), '..', 'public', 'icons');

/* ---------------- PNG 编码 ---------------- */
const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    table[n] = c >>> 0;
  }
  return table;
})();

function crc32(buf) {
  let crc = 0xffffffff;
  for (let i = 0; i < buf.length; i++) crc = CRC_TABLE[(crc ^ buf[i]) & 0xff] ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
}

function chunk(type, data) {
  const len = Buffer.alloc(4);
  len.writeUInt32BE(data.length, 0);
  const typeBuf = Buffer.from(type, 'ascii');
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(Buffer.concat([typeBuf, data])), 0);
  return Buffer.concat([len, typeBuf, data, crc]);
}

function encodePng(width, height, rgba) {
  const stride = width * 4;
  const raw = Buffer.alloc((stride + 1) * height);
  for (let y = 0; y < height; y++) {
    raw[y * (stride + 1)] = 0; // filter: none
    rgba.copy(raw, y * (stride + 1) + 1, y * stride, (y + 1) * stride);
  }
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 6; // color type: RGBA
  ihdr[10] = 0;
  ihdr[11] = 0;
  ihdr[12] = 0;
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    chunk('IHDR', ihdr),
    chunk('IDAT', deflateSync(raw, { level: 9 })),
    chunk('IEND', Buffer.alloc(0)),
  ]);
}

/* ---------------- 绘制 ---------------- */
const hex = (s) => [parseInt(s.slice(1, 3), 16), parseInt(s.slice(3, 5), 16), parseInt(s.slice(5, 7), 16)];
const TOP = hex('#7c5cff');
const BOTTOM = hex('#241546');
const GLYPH = [255, 255, 255];

function inCircle(x, y, cx, cy, r) {
  return (x - cx) ** 2 + (y - cy) ** 2 <= r * r;
}
function inRect(x, y, x0, y0, x1, y1) {
  return x >= x0 && x <= x1 && y >= y0 && y <= y1;
}
function inPolygon(x, y, pts) {
  let inside = false;
  for (let i = 0, j = pts.length - 1; i < pts.length; j = i++) {
    const [xi, yi] = pts[i];
    const [xj, yj] = pts[j];
    if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}

// 归一化坐标下的 ♫ 图形（两个符头 + 两个符干 + 一条符梁）
const BEAM = [
  [0.4, 0.245],
  [0.82, 0.175],
  [0.82, 0.255],
  [0.4, 0.325],
];

function glyphHit(x, y) {
  if (inCircle(x, y, 0.315, 0.695, 0.108)) return true;
  if (inCircle(x, y, 0.705, 0.625, 0.108)) return true;
  if (inRect(x, y, 0.393, 0.245, 0.47, 0.695)) return true; // 左符干
  if (inRect(x, y, 0.763, 0.175, 0.84, 0.625)) return true; // 右符干
  if (inPolygon(x, y, BEAM)) return true;
  return false;
}

function render(size, { rounded, glyphScale }) {
  const SS = 4;
  const rgba = Buffer.alloc(size * size * 4);
  const radius = rounded ? size * 0.22 : 0;
  // 图形在画布中的缩放：maskable 需要预留安全区
  const gSize = size * glyphScale;

  for (let py = 0; py < size; py++) {
    for (let px = 0; px < size; px++) {
      // 背景对角渐变（左上偏亮）
      const t = Math.min(1, Math.max(0, (px / size) * 0.55 + (py / size) * 0.45));
      const bg = [0, 1, 2].map((i) => Math.round(TOP[i] + (BOTTOM[i] - TOP[i]) * t));

      // 圆角遮罩（按子采样算覆盖率）
      let edgeAlpha = 1;
      if (radius > 0) {
        let inside = 0;
        for (let sy = 0; sy < SS; sy++) {
          for (let sx = 0; sx < SS; sx++) {
            const x = px + (sx + 0.5) / SS;
            const y = py + (sy + 0.5) / SS;
            const cx = Math.min(Math.max(x, radius), size - radius);
            const cy = Math.min(Math.max(y, radius), size - radius);
            if ((x - cx) ** 2 + (y - cy) ** 2 <= radius * radius) inside++;
          }
        }
        edgeAlpha = inside / (SS * SS);
      }

      // 图形覆盖率
      let hits = 0;
      for (let sy = 0; sy < SS; sy++) {
        for (let sx = 0; sx < SS; sx++) {
          const x = px + (sx + 0.5) / SS;
          const y = py + (sy + 0.5) / SS;
          const gx = (x - (size - gSize) / 2) / gSize;
          const gy = (y - (size - gSize) / 2) / gSize;
          if (gx >= 0 && gx <= 1 && gy >= 0 && gy <= 1 && glyphHit(gx, gy)) hits++;
        }
      }
      const gAlpha = hits / (SS * SS);
      const color = [0, 1, 2].map((i) => Math.round(bg[i] * (1 - gAlpha) + GLYPH[i] * gAlpha));
      const offset = (py * size + px) * 4;
      rgba[offset] = color[0];
      rgba[offset + 1] = color[1];
      rgba[offset + 2] = color[2];
      rgba[offset + 3] = Math.round(255 * edgeAlpha);
    }
  }
  return encodePng(size, size, rgba);
}

mkdirSync(OUT_DIR, { recursive: true });
const outputs = [
  ['icon-192.png', 192, { rounded: true, glyphScale: 0.62 }],
  ['icon-512.png', 512, { rounded: true, glyphScale: 0.62 }],
  ['icon-maskable-512.png', 512, { rounded: false, glyphScale: 0.5 }],
];
for (const [name, size, opts] of outputs) {
  const png = render(size, opts);
  writeFileSync(resolve(OUT_DIR, name), png);
  console.log(`wrote ${name} (${size}x${size}, ${(png.length / 1024).toFixed(1)} KB)`);
}
