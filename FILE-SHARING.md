# File sharing API

Implemented on `main`, integrating the backend from `integrate-frontend` commit
`814ecebdac0cfc4fd248be0317ea1ca6e525bed6`.

All three endpoints use the existing `Authorization: Bearer <token>` sessions.
The server runs the additive, repeatable `002_file_shares.sql` migration at
startup after the existing migration. Existing user/file records are preserved.
The new foreign keys cascade only when their referenced user or file is deleted;
revoking a share never deletes the original file or its Swift object.

## Contract

### POST /files/{id}/shares

Only the owner can share. Body (exact registered username, case sensitive):

```json
{"username":"cloud_storage_test"}
```

Returns **201** with this shape (IDs and dates are illustrative):

```json
{"id":1,"file_id":12,"shared_with_user_id":7,"created_at":"2026-11-02 20:00:00+00"}
```

Keep `shared_with_user_id` to revoke the share later. Repeating the same request
returns the existing share with 201 and the same ID/creation time. A unique
constraint also prevents duplicates under concurrent requests. Self-sharing,
empty usernames, malformed/trailing JSON and unknown JSON fields return **400**.
The request body is limited to 1 MiB. A missing file, a non-owned file, or a
missing recipient returns **404**; ownership is checked before looking up users.

### GET /shared-files

Returns **200** and only the caller's received shares, newest first:

```json
[{"id":12,"filename":"report.txt","size":42,"uploaded_at":"2026-11-02 19:00:00+00","owner_username":"alice","shared_at":"2026-11-02 20:00:00+00"}]
```

An empty result is `[]`. Internal storage keys and password/session data are
never returned. `GET /files` still lists only files owned by the caller.

### DELETE /files/{id}/shares/{userId}

Only the owner can revoke. `userId` is the recipient's numeric user ID from the
share response. Returns **204**, including when the share is already absent.
A non-owned or missing file returns **404**. Invalid/non-positive IDs return
**400**. The recipient cannot revoke or manage shares, including their own.

### Download and permissions

The existing **GET /files/{id}** now allows the owner or an explicitly shared
recipient. Everyone else receives **404**. The storage key, object and ownership
remain unchanged. Every download checks the current database permissions; after
revocation commits, subsequent downloads return 404 and the received-share list
excludes the file. A download already authorized/in progress is not cancelled;
previously downloaded copies cannot be recalled.

Recipients cannot share onward. File deletion is **not implemented** in the
existing API; `DELETE /files/{id}` remains **405** for all users. No delete
endpoint or additional user-management endpoint is introduced.

Missing, invalid, expired and logged-out sessions receive **401** on the new
endpoints and downloads. Unsupported methods return **405**; there are no public
sharing links or anonymous access.

## Local tests (Windows PowerShell)

Requirements: Go matching `go.mod` (1.26.5), Docker Desktop in Linux-container
mode. Use this disposable test database, never the deployed database. Run these
commands from `7project` on `feature/file-sharing`:

```powershell
docker run --name dat515-sharing-test -e POSTGRES_USER=cloudstorage -e POSTGRES_PASSWORD=local-test-only -e POSTGRES_DB=cloudstorage -p 127.0.0.1:55432:5432 -d postgres:16
docker exec dat515-sharing-test pg_isready -U cloudstorage -d cloudstorage
```

Wait until `pg_isready` says accepting connections, then initialize the tables
needed by the pre-existing tests:

```powershell
Get-ChildItem internal/db/migrations/*.sql | Sort-Object Name | ForEach-Object {
    Get-Content -Raw $_.FullName | docker exec -i dat515-sharing-test psql -U cloudstorage -d cloudstorage -v ON_ERROR_STOP=1
    if ($LASTEXITCODE -ne 0) { throw "Migration failed: $($_.Name)" }
}
$env:POSTGRES_HOST = '127.0.0.1'
$env:POSTGRES_PORT = '55432'
$env:POSTGRES_USER = 'cloudstorage'
$env:POSTGRES_PASSWORD = 'local-test-only'
$env:POSTGRES_DB = 'cloudstorage'
$env:REQUIRE_DATABASE_TESTS = '1'
go test -count=1 -v ./...
go test -race -count=1 -v -run 'Test(FileSharing|SharingRequiresAuthentication)' ./internal/db ./internal/handler
go vet ./...
```

To watch only the owner/recipient lifecycle:

```powershell
go test -count=1 -v ./internal/handler -run '^TestFileSharingLifecycle$'
```

These HTTP tests run the real handlers, cookie session checks, multipart upload,
PostgreSQL queries and migrations. Only Swift storage is replaced by an in-memory
test store; download bytes are compared exactly. No JumpVM or OpenStack access
is needed. The sharing tests create isolated schemas and remove them afterward.
Existing tests create and clean up their own uniquely named fixture users.
`REQUIRE_DATABASE_TESTS=1` prevents the new database tests silently skipping when
the database password is missing. Plain `go test ./...` without database settings
still runs unit tests but skips database-dependent tests.

Clean up the disposable container and test-only settings when done:

```powershell
docker rm -f dat515-sharing-test
Remove-Item Env:POSTGRES_HOST, Env:POSTGRES_PORT, Env:POSTGRES_USER, Env:POSTGRES_PASSWORD, Env:POSTGRES_DB, Env:REQUIRE_DATABASE_TESTS
```

On Linux/macOS, use the same container, pipe the SQL files in name order with `cat` into
`docker exec -i ... psql ...`, and set the same variables using `export` before
running the Go commands.

## Coverage and handoff

The lifecycle test covers sharing, listing, exact download bytes, owner-only
listing, private-file isolation, non-owner sharing/revocation attempts,
unsupported deletion, malformed requests, duplicate shares, missing recipients,
missing/expired/revoked sessions, revocation and re-sharing. Database tests cover
concurrent duplicate requests, foreign keys, cascades, ownership enforcement in
SQL, invalid IDs and preserving data when migrations run again.

The separate `file-sharing-tests.yml` workflow runs all Go tests, plus the sharing tests with the race
detector, against a disposable native PostgreSQL 16 service. It does not publish
images or use production credentials. The workflow uses test credentials and does not deploy the application.

The frontend now includes **Share** for owned files, **Shared with me** for
received files, and owner-controlled revocation in a sharing dialog. The Python
development proxy forwards the new routes. See frontend/README.md for usage.
The dialog keeps only receipts from the current sign-in session; there is no
owner-side share-list endpoint in the agreed API. Earlier shares can be revoked
by entering the recipient ID from their original confirmation. No new API
endpoints or persistent browser storage have been introduced.

Coordinate production reverse-proxy routing for `/shared-files` and sharing
POST/DELETE requests with the infrastructure owner when integrating. The production acceptance check should use two existing test
accounts: upload as A, share with B, download/compare as B, revoke as A, verify B
gets 404, and verify A still downloads the original. See [the final acceptance procedure](report.md#final-acceptance-test) for the deployed-revision evidence to capture.
