import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

test('custom Playwright scripts can interact with pages and export screenshots', { timeout: 30_000 }, async (t) => {
  const web = createServer((_, res) => {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end(`<!doctype html><title>测试页</title>
      <label for="name">Name</label><input id="name">
      <button onclick="document.getElementById('result').textContent = 'Hello ' + document.getElementById('name').value">Confirm</button>
      <h1 id="result">Before</h1>`);
  });
  web.listen(0, '127.0.0.1');
  t.after(() => new Promise(resolve => web.close(resolve)));
  await once(web, 'listening');
  const url = `http://127.0.0.1:${web.address().port}/`;
  const cwd = await mkdtemp(join(tmpdir(), 'yuki-playwright-test-'));
  t.after(() => rm(cwd, { recursive: true, force: true }));

  const prefix = 'browser-0123456789abcdef0123456789abcdef';
  const worker = spawn(process.execPath, [fileURLToPath(new URL('./worker.mjs', import.meta.url))], {
    cwd,
    env: { ...process.env, YUKI_SCREENSHOT_PREFIX: prefix },
    stdio: ['pipe', 'pipe', 'pipe'],
  });
  t.after(() => worker.kill());
  let output = '';
  worker.stdout.setEncoding('utf8').on('data', chunk => { output += chunk; });
  worker.stderr.setEncoding('utf8').on('data', chunk => { output += chunk; });
  worker.stdin.end(`
    await page.goto(${JSON.stringify(url)});
    console.log(await page.title());
    await page.getByRole('textbox', { name: 'Name' }).fill('Yuki');
    await page.getByRole('button', { name: 'Confirm' }).click();
    console.log(await page.locator('h1').textContent());
    const second = await context.newPage();
    await second.goto(${JSON.stringify(url)});
    console.log(browser.contexts()[0].pages().length);
    await screenshot(page);
    await screenshot(second);
  `);

  const [code] = await once(worker, 'close');
  assert.equal(code, 0, output);
  assert.match(output, /测试页\nHello Yuki\n2/);
  for (const index of [1, 2]) {
    const png = await readFile(join(cwd, `${prefix}-${index}.png`));
    assert.equal(png.subarray(0, 8).toString('hex'), '89504e470d0a1a0a');
    assert.equal(png.readUInt32BE(16), 1280);
    assert.equal(png.readUInt32BE(20), 800);
  }
});
