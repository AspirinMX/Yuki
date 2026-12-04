import { writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { chromium } from 'playwright';

const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
const operationTimeout = 15_000;
const maxScreenshotBytes = 8 * 1024 * 1024;
const prefix = process.env.YUKI_SCREENSHOT_PREFIX;
const workspace = process.cwd();
let browser;

try {
  if (!/^browser-[0-9a-f]{32}$/.test(prefix ?? '')) throw new Error('missing screenshot prefix');
  process.stdin.setEncoding('utf8');
  let script = '';
  for await (const chunk of process.stdin) script += chunk;
  const execute = new AsyncFunction('browser', 'context', 'page', 'screenshot', '"use strict";\n' + script);

  browser = await chromium.launch({
    headless: true,
    chromiumSandbox: true,
    timeout: operationTimeout,
    args: ['--disable-quic'],
  });
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1 });
  context.setDefaultTimeout(operationTimeout);
  context.setDefaultNavigationTimeout(operationTimeout);
  const page = await context.newPage();
  let count = 0;
  async function screenshot(target = page) {
    if (count >= 3) throw new Error('a script can export at most three screenshots');
    const name = `${prefix}-${++count}.png`;
    const png = await target.screenshot({ type: 'png', animations: 'disabled', timeout: operationTimeout });
    if (png.length > maxScreenshotBytes) throw new Error('screenshot exceeds 8 MiB');
    await writeFile(join(workspace, name), png, { flag: 'wx', mode: 0o644 });
    return name;
  }

  await execute(browser, context, page, screenshot);
} catch (error) {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
} finally {
  await browser?.close();
}
