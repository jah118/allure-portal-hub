# HTTP interfaces

The machine-readable contract is [OpenAPI 3.1](../internal/api/openapi.yaml), served at `/openapi.json` on the portal
origin. `/docs` renders it with Scalar, a Swagger UI alternative. Served server URLs reflect `BASE_URL` and
`REPORT_BASE_URL`; the checked-in document uses the local defaults. The viewer is a read-only reference with request
examples. Use the official CLI or another HTTP client for authenticated requests and uploads; no browser CORS or
credential proxy is provided.

To update the contract, edit `internal/api/openapi.yaml` and run `make openapi`. [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen)
generates the portal JSON API routes and the `ServerInterface` that `internal/portal/api.go` implements, so an operation
without a handler does not compile. Go tests validate the spec and check that every documented operation is routed, model
fields, security requirements, origin substitution, and documentation isolation. The documentation HTML pins
Scalar's version and SHA-384 integrity hash together; verify both when upgrading. The UI needs jsDelivr access; the spec
download has no CDN dependency.

All routes below use the **portal origin**, except the native publishing and report-viewer routes. Public JSON contains only
report/project metadata. JSON request errors have `{ "error": "message" }`. Browser form errors return HTML with the
same error status and preserve non-secret form values; passwords are never echoed back.

Catalog reports may contain an optional `publicationError` with a safe recovery message. It clears after a successful
retry. Diagnostics never contain raw upstream responses or tokens. `updatedAt` tracks publication activity; a background
failed recovery does not extend draft lifetime. The project page also offers known branches as a selector.

Portal report links and latest-report resolution now use `REPORT_BASE_URL/-/view/{id}`. Its toolbar links back to the
owning project's history with the report branch selected. The viewer embeds the unchanged native report at `/{id}`
on the report origin; existing native URLs and CI-published URLs remain valid. Only ready reports belonging to a
non-deleting project have a viewer. No portal session is needed, and the viewer does not load portal credentials.
The `/-/` prefix cannot collide with a valid native report ID. The direct-report link follows native history
navigation and includes the currently selected test when opened.

## Management

Sign in through `POST /login` with form fields `username` and `password`. Browser requests from other origins are rejected. Keep the
returned HttpOnly session cookie (`__Host-allure-portal-hub_session` over HTTPS, `allure-portal-hub_session` otherwise). `GET /api/v1/session` returns the current user and CSRF token. Include `X-CSRF-Token`
and `Content-Type: application/json` on mutations. Browser forms use the hidden `csrf` field. Sessions expire after 12
hours and are invalidated when a user's password, role, or enabled status changes.

Read routes are public. Everything that changes data, and token and user listings, live under `/api/v1/admin` and
need a session; owners manage their own projects and administrators manage everything.

| Route                                                       | Access / behavior                                                                    |
|-------------------------------------------------------------|--------------------------------------------------------------------------------------|
| `GET /api/v1/session`                                       | Signed-in user and CSRF token                                                        |
| `GET /api/v1/projects`                                      | Public project list                                                                  |
| `GET /api/v1/projects/{slug}`                               | Public project                                                                       |
| `GET /api/v1/projects/{slug}/reports?branch=...&before=...` | Up to 100 reports, newest accepted first; `before` is the last sequence of the prior page |
| `GET /api/v1/projects/{slug}/latest?branch=...`             | `{"url":"..."}` of the latest published report; the branch defaults to the main branch |
| `POST /api/v1/admin/projects`                               | Any signed-in user creates an owned project (201)                                    |
| `PUT /api/v1/admin/projects/{slug}`                         | Owner/admin edits settings; slug is immutable                                        |
| `DELETE /api/v1/admin/projects/{slug}`                      | Owner/admin starts background deletion and revokes credentials (202)                 |
| `GET, POST /api/v1/admin/projects/{slug}/tokens`            | Owner/admin lists credentials or creates a native token; secret returned once (201)  |
| `POST /api/v1/admin/projects/{slug}/tokens/{id}/rotate`     | Owner/admin replaces a credential's secret; returned once                            |
| `DELETE /api/v1/admin/projects/{slug}/tokens/{id}`          | Owner/admin revokes a credential                                                     |
| `DELETE /api/v1/admin/projects/{slug}/reports/{id}`         | Owner/admin deletes a report                                                         |
| `DELETE /api/v1/admin/projects/{slug}/branches/{branch}`    | Owner/admin deletes all current reports of a branch; the rest of the path is the branch, slashes included |
| `GET, POST /api/v1/admin/users`                             | Admin lists/creates local users (201)                                                |
| `PUT /api/v1/admin/users/{id}`                              | Admin changes a user or resets its password                                          |

Project body:
`{"slug":"service-api","name":"Service API","repositoryUrl":"https://git.example/team/api","defaultBranch":"main","enabled":true}`.
On update, send the full settings. Admins may additionally specify `ownerId`; developers cannot assign ownership to
somebody else.

Token creation body: `{"name":"Woodpecker"}`. Response:
`{"token":"ars1.…","credential":{"id":"…","name":"Woodpecker",…}}`.

User body: `{"username":"developer","password":"at least 15 characters","role":"developer","enabled":true}`. Roles are
`admin` or `developer`. On update, leave `password` empty to retain it. The last enabled administrator must remain
enabled. Password resets and changes to role or enabled status invalidate that user's sessions; unchanged saves and
username changes keep sessions active. Project tokens remain project-owned.

HTML forms are not part of this API: they post to `/admin/...` page routes, which redirect on success and re-render
the page with the error otherwise.

## Report and publishing origin

`Authorization: Bearer ars1.…` authenticates the project token. The native protocol accepts current pinned Allure
clients, with raw PUT uploads; deprecated multipart upload endpoints are deliberately not exposed.

| Route                                   | Behavior                                                                                                   |
|-----------------------------------------|------------------------------------------------------------------------------------------------------------|
| `POST /api/reports`                     | Native draft creation; caller UUID is permanently bound to the token's project and original branch         |
| `PUT /api/reports/{id}`                 | Native draft update, preserving project and branch                                                         |
| `PUT /api/reports/{id}/files?path=...`  | Raw report upload; `Content-Length` required                                                               |
| `PUT /api/assets?path=...`              | Raw shared asset upload; existing paths accept only identical bytes                                        |
| `POST /api/reports/{id}/complete`       | Native completion with `historyPoint`; retries are safe and visibility waits for upstream confirmation     |
| `GET /api/history?branch=...&limit=...` | Native history; `repo` is forced to the token's project                                                    |
| `POST /api/report/{id}/delete`          | Native client cleanup, limited to unfinished drafts                                                        |
| `POST /api/reports/{id}/metadata`       | Hub helper extension for `{commitSha,buildUrl,prUrl,prNumber,targetBranch}`; scoped to the token's project |
| `GET /{id}/...`, `GET /assets/...`      | Public unchanged Allure reports and assets                                                                 |
| `GET /reports/tree?repo={slug}`         | Upstream public branch browser                                                                             |
| `GET /api/ping`                         | Upstream health                                                                                            |

The publishing gateway denies other API routes, including bootstrap token issuance and project main-branch
administration. Storage is private and only the Go application can reach those routes. Changing `repo` in a client
request cannot escape the project binding. Paths reject traversal and Windows separators. Completed report content
cannot be overwritten. Metadata updates change only the portal catalog.

Public portal links: `/p/{slug}`, `/p/{slug}?branch=feature%2Fname`, and `/p/{slug}/latest?branch=feature%2Fname`.
Latest selects the newest **accepted, successfully published** report, regardless of completion ordering. Exact report
URLs remain stable until deletion or native retention.

The Latest report button resolves the report before navigating. A missing report or failed request opens a dialog on
the project page; Close or Escape dismisses it. Direct browser visits to a branch with no published report render the
project page with the same dialog and HTTP 404. Ordinary successful visits still redirect with HTTP 302. The button
resolves the report through `GET /api/v1/projects/{slug}/latest`.
