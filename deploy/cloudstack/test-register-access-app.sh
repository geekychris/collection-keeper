#!/usr/bin/env bash
# Tests register-access-app.sh with stubbed kubectl, ssh and curl: nothing real is contacted.
#   deploy/cloudstack/test-register-access-app.sh
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
S="$here/register-access-app.sh"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
mkdir "$T/bin"
fails=0
ok()   { echo "ok   $1"; }
bad()  { echo "FAIL $1"; fails=$((fails+1)); }
check() { if eval "$2"; then ok "$1"; else bad "$1"; fi; }

# kubectl stub: logs "app|cs argv" to $T/calls; Secret state in $T/secret; create reads stdin.
cat > "$T/bin/kubectl" <<'STUB'
#!/usr/bin/env bash
echo "kubectl $*" >> "$STUB_DIR/calls"
case "$*" in
  *"create namespace"*) echo "apiVersion: v1" ;;
  "apply -f -") cat >/dev/null ;;
  *"get secret"*"-o jsonpath"*) [ -f "$STUB_DIR/secret" ] && base64 -w0 < "$STUB_DIR/secret" ;;
  *"get secret"*) [ -f "$STUB_DIR/secret" ] ;;
  *"create secret"*) cat > "$STUB_DIR/secret"; echo "created" >> "$STUB_DIR/creates" ;;
esac
STUB
cat > "$T/bin/ssh" <<'STUB'
#!/usr/bin/env bash
echo "ssh $*" >> "$STUB_DIR/calls"
cat > "$STUB_DIR/ssh.stdin"
printf '%s\n' "${STUB_HTTP:-200}"; echo '{}'
exit "${STUB_SSH_RC:-0}"
STUB
cat > "$T/bin/curl" <<'STUB'
#!/usr/bin/env bash
echo "curl $*" >> "$STUB_DIR/calls"
STUB
chmod +x "$T"/bin/*

run() { # run ARGS... ; env from caller; output in $T/out
  rm -f "$T"/calls "$T"/secret "$T"/creates "$T"/ssh.stdin
  STUB_DIR="$T" PATH="$T/bin:$PATH" OIDC_ZONE=example.com OIDC_PROXY_IP=10.0.0.5 \
    OIDC_CLOUDSTACK_SSH=cs@host "$@" > "$T/out" 2>&1
}
export -f run 2>/dev/null || true

# render_offline
run "$S" --render; rc=$?
check "render exits 0" "[ $rc = 0 ]"
check "render prints valid JSON" "python3 -c 'import json;d=json.load(open(\"$T/out\"));assert d[\"name\"]==\"Collection Keeper\" and d[\"roles\"]==[\"admin\",\"user\"] and d[\"routes\"]==[\"collections\"] and d[\"public\"] is False and \"secretSha256\" not in d and \"https://collections.example.com/login/oauth2/code/oidc\" in d[\"redirectUris\"] and \"https://collections.example.com/login/oauth2/code/cloudstack\" in d[\"redirectUris\"]'"
check "render contacts nothing" "[ ! -e $T/calls ]"

# render_port
run env OIDC_PROXY_HTTPS_PORT=8443 "$S" --render
check "port adds :port redirect and logout" "grep -q 'collections.example.com:8443/login/oauth2/code/oidc' $T/out && grep -q 'collections.example.com:8443/\"' $T/out"

# render_bad_settings
run env OIDC_ZONE= "$S" --render;           rc=$?; check "missing zone fails" "[ $rc != 0 ] && grep -q OIDC_ZONE $T/out"
run env OIDC_PROXY_IP=nope "$S" --render;   rc=$?; check "bad proxy ip fails" "[ $rc != 0 ] && grep -q OIDC_PROXY_IP $T/out"
run env OIDC_ZONE='Bad Zone' "$S" --render; rc=$?; check "bad zone fails" "[ $rc != 0 ]"

# register: secret_never_leaks, secret_made_in_app_cluster
run env APP_KUBECTL="kubectl" "$S"; rc=$?
secret="$(cat "$T/secret" 2>/dev/null)"
hash="$(printf '%s' "$secret" | sha256sum | cut -d' ' -f1)"
check "register succeeds on 200" "[ $rc = 0 ]"
check "secret was generated (non-empty)" "[ -n '$secret' ]"
check "secret not in output" "! grep -qF -- '$secret' $T/out"
check "secret not in any argv" "! grep -qF -- '$secret' $T/calls"
check "secret not in ssh payload" "! grep -qF -- '$secret' $T/ssh.stdin"
check "payload secretSha256 = sha256(secret)" "python3 -c 'import json;assert json.load(open(\"$T/ssh.stdin\"))[\"secretSha256\"]==\"$hash\"'"
check "payload keeps client JSON" "python3 -c 'import json;d=json.load(open(\"$T/ssh.stdin\"));assert d[\"routes\"]==[\"collections\"]'"
check "ssh targets cloud-stack api pod PUT" "grep -q 'ssh .*cs@host' $T/calls && grep -q 'v1/access/apps/collection-keeper' $T/calls"
check "Secret created once, in the app namespace" "[ \"\$(wc -l < $T/creates | tr -d ' ')\" = 1 ] && grep -q 'kubectl -n collection-keeper create secret generic collection-keeper-oidc' $T/calls"
check "no secret creation via ssh" "! grep '^ssh' $T/calls | grep -q 'create secret'"

# existing Secret is reused
rm -f "$T/calls" "$T/creates"; echo -n existing-secret > "$T/secret"
STUB_DIR="$T" PATH="$T/bin:$PATH" OIDC_ZONE=example.com OIDC_PROXY_IP=10.0.0.5 OIDC_CLOUDSTACK_SSH=cs@host "$S" >"$T/out" 2>&1
check "existing Secret is not recreated" "[ ! -e $T/creates ]"
check "existing Secret's hash is sent" "grep -q $(printf existing-secret | sha256sum | cut -d' ' -f1) $T/ssh.stdin"

# APP_KUBECTL override
run env APP_KUBECTL="kubectl --context mp" "$S"
check "APP_KUBECTL with args is honoured" "grep -q 'kubectl --context mp -n collection-keeper get secret' $T/calls"

# register_status
run env STUB_HTTP=404 "$S"; rc=$?; check "404 fails" "[ $rc != 0 ]"
run env STUB_HTTP=500 "$S"; rc=$?; check "500 fails" "[ $rc != 0 ]"
run env STUB_HTTP=200 "$S"; rc=$?; check "200 succeeds" "[ $rc = 0 ]"
run env OIDC_CLOUDSTACK_SSH= "$S"; rc=$?; check "missing OIDC_CLOUDSTACK_SSH fails" "[ $rc != 0 ]"

if command -v shellcheck >/dev/null; then
  if shellcheck "$S" "$here/test-register-access-app.sh"; then ok shellcheck; else bad shellcheck; fi
fi
if [ "$fails" = 0 ]; then echo "all passed"; exit 0; else echo "$fails failed"; exit 1; fi
