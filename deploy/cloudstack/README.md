# Site wiring for cloud-stack

What a cloud-stack site needs to know about Collection Keeper, kept in this repo
(cloud-stack `docs/APP_SIGN_IN.md`, checklist W1–W4).

| File | What it is |
|---|---|
| `register-access-app.sh` | W1/W2: registers OIDC client `collection-keeper`. Makes Secret `collection-keeper/collection-keeper-oidc` in the app's cluster; only its SHA-256 leaves. `--render` prints the client JSON and contacts nothing. |
| `proxyRoutes.snippet.yaml` | W3: route `collections` (`exposure: login`, `publicPaths: [/api/v1/]`). Merge under `proxyRoutes:` in the site's inventory. |
| `inventory.snippet.yaml` | W4: the service line. Merge under `services:`. |
| `test-register-access-app.sh` | Stubbed tests (no kubectl/ssh/network). |

```sh
OIDC_ZONE=hitorro.com OIDC_PROXY_IP=192.168.1.x OIDC_CLOUDSTACK_SSH=user@spark \
  deploy/cloudstack/register-access-app.sh --render   # then without --render to register
```

Run it where `kubectl` (or `APP_KUBECTL`) points at the app's cluster and ssh to the cloud-stack
host works. Settings are listed at the top of the script. Rerunning is safe: the Secret is made once
and the registration is replaced (both `/login/oauth2/code/oidc` and the older
`/login/oauth2/code/cloudstack` redirects are kept, because cloud-stack's `deploy/collection-keeper`
still registers the same client until it is removed).

The snippets use top-level `services:` / `proxyRoutes:` keys so they parse with cloud-stack's strict
`infra.Parse` once merged, and `proxyrouter.BuildTable` resolves `collections` from them.
