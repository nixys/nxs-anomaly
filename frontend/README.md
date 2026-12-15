# nxs-anomaly frontend

Standalone web UI for nxs-anomaly. It replaces the Grafana OnCall plugin as the
product's frontend and talks **only** to the native management API (`/api/v1`) —
the Grafana compatibility layer (`/api/internal/v1`) is not used anywhere.

Stack: Vite + React + TypeScript, Mantine 9, TanStack Query, React Router.

## Pages

The page split mirrors Grafana OnCall, adapted to the nxs-anomaly domain model.

| Page | Route | Backend |
|---|---|---|
| Home | `/` | `/api/v1/overview` |
| Alert groups | `/alert-groups`, `/alert-groups/:id` | list/get, acknowledge, unacknowledge, resolve, unresolve, silence, bulk actions, timeline |
| Alerts | `/alerts` | `/api/v1/alerts` for event CSV and `/api/v1/handovers` for overlapping incidents, notes and tasks |
| Business impact | `/business-impact` | `/api/v1/business-impact` for service settings and currency reports, `/review` for confirmed loss and `/metric` for Enterprise Prometheus queries |
| Users | `/users` | users CRUD, manager access, duty-on / duty-off |
| Teams | `/teams` | teams CRUD |
| Integrations | `/integrations`, `/integrations/:id` | integrations CRUD, rotate-key, routes, notification policy, templates, `routes/debug/{key}` |
| Escalation chains | `/escalation-chains` | chains CRUD and escalation step editor |
| Schedules | `/schedules`, `/schedules/:id` | schedules CRUD, shifts, overrides, on-call |
| Notifications | `/notifications` | notifications, delivery-attempts, `escalations/run` |
| Insights | `/insights` | `/api/v1/insights/summary` and `/api/v1/history` |
| Maintenance | `/maintenance` | scheduled maintenance windows |
| Audit | `/audit` | administrative audit trail |
| Setup and readiness | `/setup`, `/readiness` | setup wizard and readiness checks |
| Reports (Enterprise) | `/reports` | on-call quality reports |
| Settings | `/settings` | health and readiness, ChatOps channels and messages, active sessions and mobile pairing |

OnCall's "Outgoing webhooks" page has no counterpart entity here — outgoing
webhooks are a `TRIGGER_WEBHOOK` escalation step, so their runtime lives on the
Notifications page and their configuration in the chain editor.

## Development

```bash
npm ci
npm run dev          # http://localhost:3100
```

Vite proxies `/api`, `/health`, `/live` and `/integrations/v1` to `http://localhost:8080`.
Point it elsewhere with `NXS_ANOMALY_API_URL`:

```bash
NXS_ANOMALY_API_URL=http://staging:8080 npm run dev
```

Other scripts: `npm run typecheck`, `npm run build`, `npm run preview`.

### If `npm test` cannot start

If Rolldown reports a missing native binding after switching platforms, run the following in `frontend/` on the machine that runs the tests. This reinstalls the dependencies for its OS and libc.

```bash
npm ci && npm test
```

## Authentication

On startup the UI asks `GET /api/v1/auth/methods` which sign-in methods the
deployment offers, then `GET /api/v1/auth/me` who the browser is:

- **password** — people sign in with a login and password; the session lives in
  an HttpOnly cookie, nothing is stored in the tab;
- **API key** — for service accounts and bootstrap; the key is kept in
  `localStorage` and sent as `X-API-Key`;
- **SSO (OIDC)** — Enterprise only; Community shows the button disabled with the
  reason;
- **anonymous** — disabled by default. Setting `NXS_ANOMALY_ALLOW_ANONYMOUS=true` grants admin access to unauthenticated callers for local development.

A `401` from `/auth/me` shows the sign-in screen and drops a stored key that no
longer works. Any other failure means the API is unreachable, not that the
credential is wrong: the UI says so, keeps the key and offers a retry. What a
role may do comes from `permissions` in the `/auth/me` answer; the UI disables
or explains actions the role lacks, and the backend still enforces them.

## Production

The image is nginx serving the built SPA and reverse-proxying the API, which keeps
the browser same-origin so the Go backend needs no CORS configuration.

```bash
docker build -t nxs-anomaly-frontend ./frontend
docker run -p 3100:8080 -e NXS_ANOMALY_API_UPSTREAM=api.internal:8080 nxs-anomaly-frontend
```

GitLab CI builds the image with BuildKit (`buildctl-daemonless.sh`) exactly like the Go
image — same `.buildkit` job template, its own registry build cache under
`$FRONTEND_IMAGE_NAME:buildcache`. The `npm ci` layer is keyed on `package-lock.json`,
so dependency installation is restored from that cache whenever the lockfile is
unchanged. To reproduce a CI build locally:

```bash
buildctl build \
  --frontend dockerfile.v0 \
  --local context=./frontend --local dockerfile=./frontend \
  --opt filename=Dockerfile \
  --opt build-arg:VERSION=$(git describe --tags --always) \
  --output type=image,name=nxs-anomaly-frontend:local
```

`docker compose up` brings it up on <http://localhost:3100> alongside postgres,
the API and the worker.

To serve the SPA from a different origin than the API instead, build with
`VITE_API_BASE_URL=https://api.example.com` — the backend would then need CORS
headers, which it does not currently send.
