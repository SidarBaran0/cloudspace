import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { chromium } from 'playwright';

let browser, server;
const origin = 'http://127.0.0.1:5188';
const file = { id: 1, filename: 'test.txt', size: 5, uploaded_at: '2026-10-30 10:00:00.123456+00' };
before(async () => {
  server = spawn(process.env.PYTHON || 'python3', ['serve.py', '--port', '5188'], { cwd: import.meta.dirname });
  let ready = false;
  for (let i = 0; i < 50; i++) {
    try { if ((await fetch(origin)).ok) { ready = true; break; } } catch {}
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  assert(ready, 'Frontend server did not start');
  browser = await chromium.launch({ headless: true, ...(process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}), args: ['--no-sandbox'] });
});
after(async () => { await browser?.close(); server?.kill(); });

async function withPage(run, options = {}) {
  const page = await browser.newPage(options);
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  try { await run(page); assert.deepEqual(errors, []); } finally { await page.close(); }
}
async function login(page) {
  await page.goto(origin);
  await page.fill('#username', 'student');
  await page.fill('#password', 'test-only');
  await page.click('#login-button');
  await page.waitForSelector('#dashboard:not([hidden])');
}
async function mockLogin(page) {
  await page.route('**/session', route => route.fulfill({ status: 401 }));
  await page.route('**/login', async route => {
    assert.deepEqual(route.request().postDataJSON(), { username: 'student', password: 'test-only' });
    await route.fulfill({
      status: 200,
      headers: { 'Set-Cookie': 'cloudspace_session=test-session; Path=/; HttpOnly; SameSite=Lax' },
      json: { expiresAt: '2026-11-03T12:00:00Z' }
    });
  });
}
async function waitMessage(page, fragment) {
  await page.waitForFunction(text => document.getElementById('message').textContent.includes(text), fragment);
}

test('demo: search, upload, identical download, logout, desktop and mobile', async () => withPage(async page => {
  await page.goto(origin);
  await page.click('#demo-button');
  assert.equal(await page.locator('#file-list tr').count(), 5);
  await page.fill('#search', 'proposal');
  assert.equal(await page.locator('#file-list tr').count(), 1);
  await page.fill('#search', '');
  await page.setInputFiles('#file-input', { name: 'hello.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') });
  await waitMessage(page, 'held in memory');
  const downloading = page.waitForEvent('download');
  await page.locator('.download').first().click();
  assert.equal(await readFile(await (await downloading).path(), 'utf8'), 'hello');
  await page.setViewportSize({ width: 390, height: 844 });
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await page.click('#logout');
  assert(await page.locator('#login-view').isVisible());
}, { viewport: { width: 1440, height: 1000 } }));

test('API contract: authentication, multipart, refreshed list, download, server logout', async () => withPage(async page => {
  await mockLogin(page);
  let uploaded = false, revoked = false;
  await page.route('**/files', async route => {
    assert.match(route.request().headers().cookie || '', /(?:^|; )cloudspace_session=test-session(?:;|$)/);
    if (route.request().method() === 'POST') {
      const body = route.request().postDataBuffer();
      assert(body.includes(Buffer.from('name="file"')));
      assert(body.includes(Buffer.from('hello')));
      assert.match(route.request().headers()['content-type'], /^multipart\/form-data; boundary=/);
      uploaded = true;
      await route.fulfill({ status: 201, json: file });
    } else await route.fulfill({ json: uploaded ? [file] : [] });
  });
  await page.route('**/files/1', async route => {
    assert.match(route.request().headers().cookie || '', /(?:^|; )cloudspace_session=test-session(?:;|$)/);
    await route.fulfill({ body: 'hello' });
  });
  await page.route('**/logout', async route => {
    assert.match(route.request().headers().cookie || '', /(?:^|; )cloudspace_session=test-session(?:;|$)/);
    revoked = true;
    await route.fulfill({ status: 204 });
  });
  await login(page);
  await waitMessage(page, '');
  await page.setInputFiles('#file-input', { name: 'test.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') });
  await waitMessage(page, 'has been uploaded');
  assert.match(await page.locator('#file-list tr td').nth(2).textContent(), /30 Oct 2026/);
  const downloading = page.waitForEvent('download');
  await page.click('.download');
  assert.equal(await readFile(await (await downloading).path(), 'utf8'), 'hello');
  await page.click('#logout');
  await page.waitForSelector('#login-view:not([hidden])');
  assert(revoked);
  assert.equal(await page.evaluate(() => localStorage.length + sessionStorage.length), 0);
}));

test('invalid credentials and unreachable backend show useful errors', async () => withPage(async page => {
  await page.route('**/login', route => route.fulfill({ status: 401 }));
  await page.goto(origin);
  await page.fill('#username', 'student'); await page.fill('#password', 'wrong');
  await page.click('#login-button');
  await waitMessage(page, 'Incorrect username');
  assert(await page.locator('#login-view').isVisible());
  await page.route('**/login', route => route.fulfill({ status: 502 }));
  await page.click('#login-button');
  await waitMessage(page, 'Check your port-forward');
}));

test('expired session returns to login and clears files', async () => withPage(async page => {
  await mockLogin(page);
  let expired = false;
  await page.route('**/files', route => route.fulfill(expired ? { status: 401 } : { json: [file] }));
  await login(page);
  await page.waitForSelector('#file-list tr');
  expired = true;
  await page.click('#refresh');
  await waitMessage(page, 'session expired');
  assert(await page.locator('#login-view').isVisible());
  assert.equal(await page.locator('#file-list tr').count(), 0);
}));

test('successful upload with failed refresh does not suggest uploading twice', async () => withPage(async page => {
  await mockLogin(page);
  let uploaded = false;
  await page.route('**/files', async route => {
    if (route.request().method() === 'POST') {
      uploaded = true; await route.fulfill({ status: 201, json: file });
    } else await route.fulfill(uploaded ? { status: 500 } : { json: [] });
  });
  await login(page);
  await page.setInputFiles('#file-input', { name: 'test.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') });
  await waitMessage(page, 'do not upload it again');
  assert(!(await page.locator('#upload-button').isDisabled()));
}));

test('missing download and oversized upload are handled', async () => withPage(async page => {
  await mockLogin(page);
  let uploads = 0;
  await page.route('**/files', route => {
    if (route.request().method() === 'POST') uploads++;
    return route.fulfill({ json: [file] });
  });
  await page.route('**/files/1', route => route.fulfill({ status: 404 }));
  await login(page);
  await page.waitForSelector('.download');
  await page.click('.download');
  await waitMessage(page, 'not found');
  await page.setInputFiles('#file-input', { name: 'large.txt', mimeType: 'text/plain', buffer: Buffer.alloc(10 * 1024 * 1024) });
  await waitMessage(page, 'includes upload form data');
  assert.equal(uploads, 0);
}));

test('backend connection check distinguishes health-only server from protected API', async () => withPage(async page => {
  await page.route('**/health', route => route.fulfill({ json: { status: 'ok' } }));
  let status = 404;
  await page.route('**/files', route => route.fulfill({ status }));
  await page.goto(origin);
  await page.locator('.connection-check').evaluate(el => { el.open = true; });
  await page.click('#check-connection');
  await page.waitForFunction(() => document.querySelector('#connection-status').textContent.includes('not verified'));
  status = 401;
  await page.click('#check-connection');
  await page.waitForFunction(() => document.querySelector('#connection-status').textContent.includes('requires login'));
}));

test('late file-list response cannot repopulate a logged-out session', async () => withPage(async page => {
  await mockLogin(page);
  let release, received;
  const pending = new Promise(resolve => { received = resolve; });
  await page.route('**/files', async route => {
    received();
    await new Promise(resolve => { release = resolve; });
    await route.fulfill({ json: [file] });
  });
  await page.route('**/logout', route => route.fulfill({ status: 204 }));
  await login(page);
  await pending;
  await page.click('#logout');
  await page.waitForSelector('#login-view:not([hidden])');
  release();
  await page.waitForFunction(() => !document.querySelector('#login-button').disabled);
  assert.equal(await page.locator('#file-list tr').count(), 0);
}));


test('password visibility toggle preserves value and accessible state', async () => withPage(async page => {
  await page.goto(origin);
  await page.fill('#password', 'test-only');
  await page.click('#toggle-password');
  assert.equal(await page.locator('#password').getAttribute('type'), 'text');
  assert.equal(await page.locator('#toggle-password').getAttribute('aria-label'), 'Hide password');
  await page.click('#toggle-password');
  assert.equal(await page.locator('#password').getAttribute('type'), 'password');
  assert.equal(await page.locator('#password').inputValue(), 'test-only');
}));

test('sharing: owner shares by username and revokes with the returned recipient ID', async () => withPage(async page => {
  await mockLogin(page);
  await page.route('**/files', route => route.fulfill({ json: [file] }));
  let shares = 0, revokes = 0;
  await page.route('**/files/1/shares', async route => {
    assert.equal(route.request().method(), 'POST');
    assert.match(route.request().headers().cookie || '', /(?:^|; )cloudspace_session=test-session(?:;|$)/);
    assert.deepEqual(route.request().postDataJSON(), { username: 'bob' });
    shares++;
    await route.fulfill({ status: 201, json: { id: 2, file_id: 1, shared_with_user_id: 7, created_at: '2026-11-02' } });
  });
  await page.route('**/files/1/shares/7', async route => {
    assert.equal(route.request().method(), 'DELETE');
    assert.match(route.request().headers().cookie || '', /(?:^|; )cloudspace_session=test-session(?:;|$)/);
    revokes++;
    await route.fulfill({ status: 204 });
  });
  await login(page);
  await page.click('.share-file');
  assert(await page.locator('#share-dialog').isVisible());
  await page.fill('#share-username', ' bob ');
  await page.click('#submit-share');
  await page.waitForFunction(() => document.querySelector('#share-status').textContent.includes('Shared with bob'));
  await page.fill('#share-username', 'bob');
  await page.click('#submit-share');
  await page.waitForFunction(() => !document.querySelector('#submit-share').disabled);
  assert.equal(await page.locator('#share-receipts button').count(), 1);
  await page.click('#close-sharing');
  await page.click('.share-file');
  assert.equal(await page.locator('#share-receipts button').count(), 1);
  await page.getByRole('button', { name: 'Revoke access for bob' }).click();
  await page.waitForFunction(() => document.querySelector('#share-status').textContent.includes('Access revoked'));
  assert.equal(await page.locator('#share-receipts button').count(), 0);
  await page.locator('.earlier-shares summary').click();
  await page.fill('#revoke-user-id', '7');
  await page.click('#submit-revoke');
  await page.waitForFunction(() => !document.querySelector('#submit-revoke').disabled);
  assert.equal(shares, 2); assert.equal(revokes, 2);
  await page.setViewportSize({ width: 390, height: 844 });
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  const box = await page.locator('#share-dialog').boundingBox();
  assert(box.width <= 390 && box.x >= 0);
}));

test('received shares: list sender, download exact bytes, search and refresh after revocation', async () => withPage(async page => {
  await mockLogin(page);
  await page.route('**/files', route => route.fulfill({ json: [] }));
  let shared = true;
  await page.route('**/shared-files', route => {
    assert.match(route.request().headers().cookie || '', /(?:^|; )cloudspace_session=test-session(?:;|$)/);
    return route.fulfill({ json: shared ? [{ ...file, owner_username: '<img src=x onerror=alert(1)>' }] : [] });
  });
  await page.route('**/files/1', route => route.fulfill({ body: 'shared bytes\x00\xff' }));
  await login(page);
  await page.click('#shared-tab');
  await page.waitForSelector('.download');
  assert.equal(await page.locator('.share-file').count(), 0);
  assert.match(await page.locator('.file-owner').textContent(), /Shared by <img/);
  assert.equal(await page.locator('.file-owner img').count(), 0);
  await page.fill('#search', 'missing');
  assert(await page.locator('#empty-state').isVisible());
  await page.fill('#search', '');
  const downloading = page.waitForEvent('download');
  await page.click('.download');
  assert.equal(await readFile(await (await downloading).path(), 'utf8'), 'shared bytes\x00\xff');
  shared = false;
  await page.click('#refresh');
  await page.waitForFunction(() => document.querySelectorAll('#file-list tr').length === 0);
  assert.match(await page.locator('#empty-state h3').textContent(), /Nothing shared/);
  await page.click('#owned-tab');
  assert.equal(await page.locator('#owned-tab').getAttribute('aria-pressed'), 'true');
}));

test('sharing errors stay in the dialog and expired session closes it', async () => withPage(async page => {
  await mockLogin(page);
  await page.route('**/files', route => route.fulfill({ json: [file] }));
  let code = 404;
  await page.route('**/files/1/shares', route => route.fulfill({ status: code }));
  await login(page);
  await page.click('.share-file');
  await page.fill('#share-username', 'missing'); await page.click('#submit-share');
  await page.waitForFunction(() => document.querySelector('#share-status').textContent.includes('not found'));
  assert(!(await page.locator('#submit-share').isDisabled()));
  code = 400;
  await page.click('#submit-share');
  await page.waitForFunction(() => document.querySelector('#share-status').textContent.includes('cannot share'));
  code = 401;
  await page.click('#submit-share');
  await page.waitForSelector('#login-view:not([hidden])');
  assert(!(await page.locator('#share-dialog').isVisible()));
  assert.equal(await page.locator('#file-list tr').count(), 0);
  assert.equal(await page.evaluate(() => localStorage.length + sessionStorage.length), 0);
}));

test('demo makes no sharing API requests and keeps received files separate', async () => withPage(async page => {
  let calls = 0;
  await page.route('**/shared-files', route => { calls++; return route.fulfill({ json: [] }); });
  await page.goto(origin); await page.click('#demo-button');
  assert(await page.locator('.share-file').first().isDisabled());
  await page.click('#shared-tab');
  assert.equal(await page.locator('#file-list tr').count(), 0);
  assert.match(await page.locator('#collection-status').textContent(), /Sign in/);
  await page.click('#owned-tab');
  assert.equal(await page.locator('#file-list tr').count(), 5);
  assert.equal(calls, 0);
}));

test('late received-share result cannot replace the owned list after switching tabs', async () => withPage(async page => {
  await mockLogin(page);
  await page.route('**/files', route => route.fulfill({ json: [file] }));
  let release, started;
  const pending = new Promise(resolve => { started = resolve; });
  await page.route('**/shared-files', async route => {
    started(); await new Promise(resolve => { release = resolve; });
    await route.fulfill({ json: [{ ...file, filename: 'private-shared.txt', owner_username: 'alice' }] });
  });
  await login(page); await page.waitForSelector('.share-file');
  await page.click('#shared-tab'); await pending;
  await page.click('#owned-tab'); await page.waitForSelector('.share-file');
  const done = page.waitForResponse(response => response.url().endsWith('/shared-files'));
  release(); await done;
  assert.match(await page.locator('#file-list').textContent(), /test.txt/);
  assert(!(await page.locator('#file-list').textContent()).includes('private-shared'));
  assert(!(await page.locator('#refresh').isDisabled()));
}));
