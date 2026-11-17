# API guide

Open `/docs` on the portal for the full request/response reference, or download `/openapi.json`.
The source contract is [internal/api/openapi.yaml](../internal/api/openapi.yaml).
The browser viewer needs internet access to jsDelivr; the JSON contract is served locally.
Use the official publisher or an HTTP client for authenticated calls and uploads; cross-origin browser calls are unsupported.

## Public reads

These routes use the **portal origin** (`http://localhost:8080` locally):

| Route                                             | Result                                                       |
| ------------------------------------------------- | ------------------------------------------------------------ |
| `GET /api/v1/projects`                            | Projects                                                     |
| `GET /api/v1/projects/{slug}`                     | Project details                                              |
| `GET /api/v1/projects/{slug}/reports?branch=main` | Up to 100 reports, newest accepted first                     |
| `GET /api/v1/projects/{slug}/latest?branch=main`  | `{"url":"..."}` for the latest successfully published report |

When older reports exist, the response has a `Link: <...>; rel="next"` header for the next page
(or set `before` to the last report's sequence yourself). Omit `branch` on latest to use the main branch.
JSON errors use `{"error":"message"}`.

Share `/p/{slug}` for project history or `/p/{slug}/latest?branch=feature%2Fname` for a branch's latest report.
Latest redirects with 302 when available; a branch with no report returns the project page and 404.

## Management authentication

1. Send `POST /login` with form fields `username` and `password`. Keep the returned session cookie.
2. Call `GET /api/v1/session` with that cookie to get the `csrf` token.
3. For mutations under `/api/v1/admin`, send the cookie, `X-CSRF-Token`, and `Content-Type: application/json`.
   Browser clients must use the same origin.

Signed-in users can create projects. Owners manage their projects and tokens; administrators manage all projects and users.
Token and user listings also require authentication. Token secrets are returned only on creation or rotation.
See `/docs` for each endpoint and body. Project and user updates keep the settings you leave out; the slug cannot change.
Project settings include `branchUrlTemplate` for self-hosted forge links; see [branch links](publishing.md#branch-links).
Password, role and enabled-status changes end existing sessions.
A taken username or removing the last administrator returns 409.

## Publishing and report access

Use the **report origin** (`http://localhost:8081` locally) with `Authorization: Bearer ars1.…` for publishing.
Use [the publisher](publishing.md) to handle draft creation, raw file uploads, history and completion.
Uploads require `Content-Length`; completed report content cannot be overwritten.
Tokens are bound to one project. Private Storage administration routes are not exposed.

Reports at `/{id}/...` and shared assets at `/assets/...` are public.
Portal links use `/-/view/{id}`, which adds project/branch navigation around the native report.
Exact links remain valid until deletion or retention removes the report.
