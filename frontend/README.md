# Cloudspace frontend

Cloudspace uses HTML, CSS and JavaScript with a Python 3 development proxy. Run from a clean checkout of `main` and follow the [tunnel and backend access instructions](../report.md#access-the-existing-deployment) for the course deployment.

## Start the browser interface

From the repository root:

```bash
cd 7project/frontend
npm ci
API_UPSTREAM=http://127.0.0.1:8280 python3 serve.py
```

On PowerShell, use `$env:API_UPSTREAM = 'http://127.0.0.1:8280'` and `python serve.py` after `npm ci`. If the backend is forwarded to a different port, set `API_UPSTREAM` accordingly. Open **http://localhost:5173**, which matches the committed backend's trusted origin. Keep `API_BASE_URL` empty for the same-origin proxy. The server binds to loopback by default.

The browser sends the application's HTTP-only session cookie to the same origin. The proxy forwards cookies and the browser's Origin header to the Go API. It also forwards file and sharing requests and the Keycloak login and account-linking routes. For Keycloak, start the second tunnel described in the report. The browser-side Keycloak URL is `http://127.0.0.1:8180`.

## Use and verify

- Sign in with an existing test account. Upload a small file, confirm it appears in **My files**, and download it.
- To share, enter the recipient's exact username in the **Share** dialog. The recipient refreshes **Shared with me** to find and download the file. See [the sharing API and revocation behavior](../FILE-SHARING.md).
- To revoke, select a recipient shown in the current session or enter the recipient ID from a previous confirmation.
- **Explore the demo** exercises the interface with temporary local data. For evidence of real storage and access control, run the [two-account acceptance test](../report.md#final-acceptance-test) in ordinary sign-in mode.

## Automated browser and proxy checks

From this directory, use Node.js 22+ and Python 3.10+.

```bash
npm ci
npx playwright install chromium
python3 -m unittest -v test_serve.py
npm test
```

On Windows, set `$env:PYTHON = 'python'` before `npm test` if needed. Use `CHROMIUM_PATH` if using an existing Chromium installation. Browser tests use simulated API responses. The application proxy tests use a local test server.

## Troubleshooting

- A **502** indicates that the Python proxy could not reach the configured upstream. Check `API_UPSTREAM`, the JumpVM port-forward and the workstation SSH tunnel.
- A **403** for a state-changing request can indicate an Origin mismatch. Use the exact browser URL configured as `APP_ORIGIN`.
- An unauthenticated request to `/files` should return **401**. A successful health check confirms API reachability. Use a signed-in account to verify upload and download.
- The Python server is a development proxy. An external deployment needs a web server and same-origin routing for the API, along with matching HTTPS, Keycloak and cookie settings.
