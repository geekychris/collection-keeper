#!/usr/bin/env bash
# Registers Collection Keeper as an OIDC client ("collection-keeper") with the site's Access
# console (cloud-stack docs/ACCESS.md, "The client model"; docs/APP_SIGN_IN.md W1/W2).
#
# The client secret is made in THIS app's cluster (Secret collection-keeper/collection-keeper-oidc,
# key client-secret) and never printed or sent anywhere: cloud-stack only receives its SHA-256.
# Idempotent: the Secret is made once; rerunning updates the registration (PUT replaces the client).
#
#   deploy/cloudstack/register-access-app.sh [--render]
#
# --render prints the client JSON and contacts nothing (no kubectl, ssh or network).
#
# Settings (environment):
#   OIDC_ZONE                  the site's public zone (e.g. hitorro.com)          required
#   OIDC_PROXY_IP              the proxy host's LAN address                        required
#   OIDC_PROXY_HTTPS_PORT      the proxy's HTTPS port (443; Belmont's mp2: 8443)
#   OIDC_CLOUDSTACK_SSH        ssh target of the host running the site's cloud-stack (to register)
#   OIDC_CLOUDSTACK_SSH_OPTS   extra ssh options
#   OIDC_CLOUDSTACK_KUBECTL    kubectl there (default kubectl)
#   OIDC_CLOUDSTACK_NAMESPACE  cloud-stack's namespace (default cloudstack)
#   APP_KUBECTL                kubectl for the app's cluster (default kubectl; e.g. "microk8s kubectl")
#   COLLECTIONS_NAMESPACE (collection-keeper)  COLLECTIONS_OIDC_SECRET (collection-keeper-oidc)
#   COLLECTIONS_CLIENT_ID (collection-keeper)  COLLECTIONS_ROUTE (collections)
#
# This script does not depend on cloud-stack's deploy/lib/oidc.sh (docs/APP_SIGN_IN.md section 5).
set -euo pipefail
set +x

NS=${COLLECTIONS_NAMESPACE:-collection-keeper}
SECRET=${COLLECTIONS_OIDC_SECRET:-collection-keeper-oidc}
CLIENT_ID=${COLLECTIONS_CLIENT_ID:-collection-keeper}
ROUTE=${COLLECTIONS_ROUTE:-collections}
APP_KUBECTL=${APP_KUBECTL:-kubectl}

die() { echo "[register-access-app] $*" >&2; exit 1; }

render=0
case "${1:-}" in
  "") ;;
  --render) render=1 ;;
  -h|--help) sed -n '2,/^set -euo/p' "$0" | sed '$d'; exit 0 ;;
  *) die "usage: register-access-app.sh [--render]" ;;
esac

[ -n "${OIDC_ZONE:-}" ] || die "OIDC_ZONE is not set (the site's public zone, e.g. hitorro.com)"
[[ "$OIDC_ZONE" =~ ^[a-z0-9.-]+$ ]] || die "OIDC_ZONE must be a DNS zone: $OIDC_ZONE"
[ -n "${OIDC_PROXY_IP:-}" ] || die "OIDC_PROXY_IP is not set (the proxy host's LAN address)"
[[ "$OIDC_PROXY_IP" =~ ^[0-9.]+$ ]] || die "OIDC_PROXY_IP must be an IPv4 address: $OIDC_PROXY_IP"
PORT=${OIDC_PROXY_HTTPS_PORT:-443}
[[ "$PORT" =~ ^[0-9]+$ ]] || die "OIDC_PROXY_HTTPS_PORT must be a port: $PORT"
[[ "$ROUTE" =~ ^[a-z0-9-]+$ ]] || die "COLLECTIONS_ROUTE must be a route name: $ROUTE"

# Exact-match redirect and post-logout URIs: the WAN name, and at a site whose proxy is not on 443 the
# LAN name with its port. The app's path is /login/oauth2/code/oidc; the old /cloudstack one stays
# registered because a registration replaces the whole client and cloud-stack's deploy.sh still sends it.
bases=("https://$ROUTE.$OIDC_ZONE")
[ "$PORT" = 443 ] || bases+=("https://$ROUTE.$OIDC_ZONE:$PORT")
redirect="" logout=""
for b in "${bases[@]}"; do
  redirect+="${redirect:+,}\"$b/login/oauth2/code/oidc\",\"$b/login/oauth2/code/cloudstack\""
  logout+="${logout:+,}\"$b/\""
done
JSON="{\"name\":\"Collection Keeper\",\"roles\":[\"admin\",\"user\"],\"routes\":[\"$ROUTE\"],\"redirectUris\":[$redirect],\"postLogoutRedirectUris\":[$logout],\"public\":false}"

if [ "$render" = 1 ]; then printf '%s\n' "$JSON"; exit 0; fi

[ -n "${OIDC_CLOUDSTACK_SSH:-}" ] || die "OIDC_CLOUDSTACK_SSH is not set (the host running this site's cloud-stack)"
CS_KUBECTL=${OIDC_CLOUDSTACK_KUBECTL:-kubectl}
CS_NS=${OIDC_CLOUDSTACK_NAMESPACE:-cloudstack}

# 1. The Secret, in the app's cluster, only if absent. The value goes through stdin, never argv or output.
# shellcheck disable=SC2086
$APP_KUBECTL create namespace "$NS" --dry-run=client -o yaml | $APP_KUBECTL apply -f - >/dev/null
# shellcheck disable=SC2086
if ! $APP_KUBECTL -n "$NS" get secret "$SECRET" >/dev/null 2>&1; then
  openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n' |
    $APP_KUBECTL -n "$NS" create secret generic "$SECRET" --from-file=client-secret=/dev/stdin >/dev/null
  echo "  made the client secret $NS/$SECRET (not shown)"
fi

# 2. Its SHA-256, the only thing that leaves the cluster.
# shellcheck disable=SC2086
hash=$($APP_KUBECTL -n "$NS" get secret "$SECRET" -o jsonpath='{.data.client-secret}' | base64 -d | sha256sum | cut -d' ' -f1)
[[ "$hash" =~ ^[0-9a-f]{64}$ ]] || die "couldn't read the client secret $NS/$SECRET"
body="${JSON%\}},\"secretSha256\":\"$hash\"}"

# 3. PUT it through cloud-stack's api pod (which holds the API token), so no token leaves that host.
remote="$CS_KUBECTL -n '$CS_NS' exec -i deploy/cloudstack-api -c api -- sh -c 'curl -sS -o /tmp/oidc-app.json -w \"%{http_code}\" -X PUT -H \"Authorization: Bearer \$API_BEARER_TOKEN\" -H \"Content-Type: application/json\" --data-binary @- http://127.0.0.1:8080/v1/access/apps/$CLIENT_ID; echo; head -c 400 /tmp/oidc-app.json; rm -f /tmp/oidc-app.json'"
# shellcheck disable=SC2086
out=$(printf '%s' "$body" | ssh -o ConnectTimeout=15 ${OIDC_CLOUDSTACK_SSH_OPTS:-} "$OIDC_CLOUDSTACK_SSH" "bash -c $(printf '%q' "$remote")") ||
  die "couldn't reach the site's cloud-stack on $OIDC_CLOUDSTACK_SSH to register $CLIENT_ID"
case "$(printf '%s\n' "$out" | head -1)" in
  200) echo "  registered OIDC client $CLIENT_ID with the site's cloud-stack (issuer https://auth.$OIDC_ZONE)" ;;
  404) die "the site's cloud-stack doesn't know /v1/access yet (update it first): $(printf '%s\n' "$out" | tail -1)" ;;
  *) die "registering $CLIENT_ID failed: $out" ;;
esac
