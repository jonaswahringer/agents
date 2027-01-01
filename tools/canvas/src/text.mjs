/* Sizes of text without a browser. It works because diagrams are set in a monospace font:
   every character is 0.6 of the font size wide, and the wide ones (Chinese, emoji) count twice. */
const WIDE = /[\u1100-\u115f\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe6f\uff00-\uff60\uffe0-\uffe6]|\p{Extended_Pictographic}/u;

const cells = text => [...text].reduce((sum, c) => sum + (WIDE.test(c) ? 2 : 1), 0);

export const textWidth = (text, size, spacing = 0) => cells(text) * (size * 0.6 + spacing);

/** Breaks text into lines of at most `max` pixels. Long words break after a separator, or anywhere if there is none. */
export function wrap(text, size, max) {
  const room = Math.max(4, Math.floor(max / (size * 0.6)));
  const lines = [];
  let line = '';
  for (let word of text.trim().split(/\s+/)) {
    if (line && cells(line) + 1 + cells(word) <= room) { line += ` ${word}`; continue; }
    if (line) lines.push(line);
    while (cells(word) > room) {
      const head = [...word].slice(0, room).join('');
      const cut = Math.max(...['/', '.', '-', '_', ':'].map(c => head.lastIndexOf(c) + 1));
      const at = cut > room / 3 ? cut : Math.max(1, Math.floor(room / (cells(head) / [...head].length)));
      lines.push([...word].slice(0, at).join(''));
      word = [...word].slice(at).join('');
    }
    line = word;
  }
  return line ? [...lines, line] : lines;
}
