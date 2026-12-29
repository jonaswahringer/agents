/* A small driver for headless Chrome, so that the browser tests need nothing installed.
   It always starts a browser of its own with an empty profile in a temporary folder. */
import { spawn } from 'node:child_process';
import { accessSync, constants, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';

const works = path => { try { accessSync(path, constants.X_OK); return true; } catch { return false; } };

/** Set CHROME to pick a browser binary. */
export function findBrowser() {
  if (process.env.CHROME) return process.env.CHROME;
  const names = ['google-chrome', 'google-chrome-stable', 'chromium', 'chromium-browser'];
  return ['/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', '/Applications/Chromium.app/Contents/MacOS/Chromium',
    ...(process.env.PATH ?? '').split(delimiter).flatMap(folder => names.map(name => join(folder, name)))].find(works);
}

export async function openBrowser(binary = findBrowser()) {
  const profile = mkdtempSync(join(tmpdir(), 'report-browser-'));
  const child = spawn(binary, ['--headless', '--disable-gpu', '--no-first-run', '--hide-scrollbars', '--remote-debugging-port=0', `--user-data-dir=${profile}`, 'about:blank'], { stdio: ['ignore', 'ignore', 'pipe'] });
  const address = await new Promise((resolve, reject) => {
    let said = '';
    child.stderr.setEncoding('utf8').on('data', d => { said += d; const m = /listening on (ws:\S+)/.exec(said); if (m) resolve(m[1]); });
    child.once('error', reject);
    child.once('exit', () => reject(new Error(`The browser ended: ${said.slice(-300)}`)));
  });
  const socket = new WebSocket(address);
  await new Promise((resolve, reject) => { socket.onopen = resolve; socket.onerror = reject; });
  let last = 0;
  const waiting = new Map(), listeners = new Set();
  socket.onmessage = ({ data }) => {
    const m = JSON.parse(data);
    if (!m.id) { for (const l of listeners) l(m); return; }
    const { resolve, reject } = waiting.get(m.id);
    waiting.delete(m.id);
    m.error ? reject(new Error(m.error.message)) : resolve(m.result);
  };
  const send = (method, params = {}, sessionId) => new Promise((resolve, reject) => {
    waiting.set(++last, { resolve, reject });
    socket.send(JSON.stringify({ id: last, method, params, sessionId }));
  });

  return {
    /** A tab with its own storage. `touch` makes it a phone without a mouse. */
    async page({ width = 1200, height = 850, touch = false, scale = 2, downloads, context } = {}) {
      const { browserContextId } = context ?? await send('Target.createBrowserContext');
      const { targetId } = await send('Target.createTarget', { url: 'about:blank', browserContextId });
      const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true });
      const call = (method, params) => send(method, params, sessionId);
      const dialogs = [], errors = [];
      let loaded = () => {};
      listeners.add(m => {
        if (m.sessionId !== sessionId) return;
        if (m.method === 'Page.loadEventFired') loaded();
        if (m.method === 'Page.javascriptDialogOpening') { dialogs.push(m.params.message); void call('Page.handleJavaScriptDialog', { accept: true }); }
        if (m.method === 'Runtime.exceptionThrown') errors.push(m.params.exceptionDetails.exception?.description ?? m.params.exceptionDetails.text);
      });
      await Promise.all([call('Page.enable'), call('Runtime.enable')]);
      await call('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: scale, mobile: touch });
      if (touch) {
        await call('Emulation.setTouchEmulationEnabled', { enabled: true });
        await call('Emulation.setEmulatedMedia', { features: [{ name: 'hover', value: 'none' }, { name: 'pointer', value: 'coarse' }] });
      }
      if (downloads) await send('Browser.setDownloadBehavior', { behavior: 'allow', downloadPath: downloads, browserContextId });

      const page = {
        dialogs, errors, call, context: { browserContextId },
        async go(url) {
          const done = new Promise(resolve => { loaded = resolve; });
          const { errorText } = await call('Page.navigate', { url });
          if (errorText) throw new Error(errorText);
          await done;
        },
        /** Runs in the page. Arguments travel as JSON. */
        async run(fn, ...args) {
          const { result, exceptionDetails } = await call('Runtime.evaluate', { expression: `(${fn})(...${JSON.stringify(args)})`, awaitPromise: true, returnByValue: true, userGesture: true });
          if (exceptionDetails) throw new Error(exceptionDetails.exception?.description ?? exceptionDetails.text);
          return result.value;
        },
        async until(fn, ...args) {
          for (let i = 0; i < 200; i++) {
            const found = await page.run(fn, ...args);
            if (found) return found;
            await new Promise(r => setTimeout(r, 25));
          }
          throw new Error(`Never happened: ${fn}`);
        },
        /** The middle of the first element that matches, and whose text is `text` when given. */
        async at(selector, text) {
          return page.until(async (selector, text) => {
            const el = [...document.querySelectorAll(selector)].find(e => e.getClientRects().length && (text == null || e.textContent.trim() === text));
            if (!el) return null;
            let r = el.getBoundingClientRect();
            const covered = () => { const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); return !top || !(el.contains(top) || top.contains(el)); };
            if (covered()) { el.scrollIntoView({ block: 'center', behavior: 'instant' }); await new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))); r = el.getBoundingClientRect(); }
            if (covered()) return null; // a person could not reach it either
            return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
          }, selector, text);
        },
        async hover(selector, text) { await call('Input.dispatchMouseEvent', { type: 'mouseMoved', ...await page.at(selector, text) }); },
        async click(selector, text) {
          const at = await page.at(selector, text);
          if (touch) {
            await call('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [at] });
            await call('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
            return;
          }
          await call('Input.dispatchMouseEvent', { type: 'mouseMoved', ...at });
          for (const type of ['mousePressed', 'mouseReleased']) await call('Input.dispatchMouseEvent', { type, ...at, button: 'left', clickCount: 1 });
        },
        /** Twice on a word in the text, by mouse or by finger. */
        async double(word) {
          const at = await page.run(word => {
            const walk = document.createTreeWalker(document.querySelector('main'), NodeFilter.SHOW_TEXT);
            while (walk.nextNode()) {
              const from = walk.currentNode.data.indexOf(word);
              if (from < 0) continue;
              const range = document.createRange();
              range.setStart(walk.currentNode, from);
              range.setEnd(walk.currentNode, from + word.length);
              if (range.getBoundingClientRect().bottom > innerHeight - 80 || range.getBoundingClientRect().top < 0) walk.currentNode.parentElement.scrollIntoView({ block: 'center', behavior: 'instant' });
              const r = range.getClientRects()[0];
              return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
            }
          }, word);
          if (!at) throw new Error(`Not in the text: ${word}`);
          for (const clickCount of [1, 2]) {
            if (touch) {
              await call('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [at] });
              await call('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
            } else for (const type of ['mousePressed', 'mouseReleased']) await call('Input.dispatchMouseEvent', { type, ...at, button: 'left', clickCount });
          }
        },
        async type(text) { await call('Input.insertText', { text }); },
        /** Copies the text, also as HTML, and pastes it the way a person does. */
        async paste(text) {
          await page.run(text => {
            document.addEventListener('copy', e => { e.preventDefault(); e.stopPropagation(); for (const type of ['text/html', 'text/plain']) e.clipboardData.setData(type, text); }, { once: true, capture: true });
            document.execCommand('copy');
          }, text);
          await call('Input.dispatchKeyEvent', { type: 'keyDown', key: 'v', modifiers: 4, commands: ['paste'] });
          await call('Input.dispatchKeyEvent', { type: 'keyUp', key: 'v', modifiers: 4 });
        },
        async key(key, modifiers = 0) {
          const code = { Enter: 13, Escape: 27, Tab: 9, Delete: 46, ArrowUp: 38, ArrowDown: 40, ArrowLeft: 37 }[key] ?? key.toUpperCase().charCodeAt(0);
          const text = key === 'Enter' ? '\r' : key.length === 1 && !modifiers ? key : undefined;
          for (const type of ['keyDown', 'keyUp']) await call('Input.dispatchKeyEvent', { type, key, windowsVirtualKeyCode: code, modifiers, ...(type === 'keyDown' && text ? { text } : {}) });
        },
        async shot() { return Buffer.from((await call('Page.captureScreenshot', { format: 'png' })).data, 'base64'); },
        close: () => send('Target.closeTarget', { targetId }),
      };
      return page;
    },
    async close() {
      const gone = new Promise(resolve => child.once('exit', resolve));
      child.kill('SIGKILL');
      await gone;
      rmSync(profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
    },
  };
}
