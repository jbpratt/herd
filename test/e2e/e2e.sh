#!/usr/bin/env bash
set -euo pipefail

HERD="${HERD_BIN:-./bin/herd}"
QUADLET_DIR="${HOME}/.config/containers/systemd"
REPO_DIR="$(mktemp -d)"
DATA_DIR="$(mktemp -d)"

cleanup() {
    echo "--- cleanup ---"
    systemctl --user stop nginx.service 2>/dev/null || true
    rm -rf "${QUADLET_DIR}/web-stack" 2>/dev/null || true
    systemctl --user daemon-reload 2>/dev/null || true
    rm -rf "${REPO_DIR}" "${DATA_DIR}"
}
trap cleanup EXIT

fail() {
    echo "FAIL: $1"
    exit 1
}

pass() {
    echo "PASS: $1"
}

# --- Setup test repo ---
echo "=== Setting up test repo ==="
cd "${REPO_DIR}"
git init
git config user.email "test@test.com"
git config user.name "test"

mkdir -p herds

cat > nginx.container << 'EOF'
[Unit]
Description=Nginx test container

[Container]
Image=docker.io/nginx:alpine
PublishPort=18080:80

[Install]
WantedBy=default.target
EOF

cat > herds/web.yaml << 'EOF'
apiVersion: v1alpha1
kind: Herd
name: web-stack
quadlets:
  - nginx.container
EOF

git add -A
git commit -m "initial"

# --- Test 1: Initial sync ---
echo ""
echo "=== Test 1: Initial sync ==="
"${HERD}" sync \
    --repo "${REPO_DIR}" \
    --herds web-stack \
    --branch master \
    --once \
    --quadlet-dir "${QUADLET_DIR}"

# Verify file was placed.
[ -f "${QUADLET_DIR}/web-stack/nginx.container" ] || fail "nginx.container not synced"
pass "quadlet file synced"

# Give systemd a moment to start the container.
sleep 5

# Verify the service is active.
systemctl --user is-active nginx.service || fail "nginx.service not active"
pass "nginx.service is active"

# Verify nginx is responding.
curl -sf http://localhost:18080 > /dev/null || fail "nginx not responding on port 18080"
pass "nginx responding on port 18080"

# --- Test 2: Update ---
echo ""
echo "=== Test 2: Update quadlet ==="
cd "${REPO_DIR}"

cat > nginx.container << 'EOF'
[Unit]
Description=Nginx test container

[Container]
Image=docker.io/nginx:alpine
PublishPort=18080:80
Label=updated=true

[Install]
WantedBy=default.target
EOF

git add nginx.container
git commit -m "add label"

"${HERD}" sync \
    --repo "${REPO_DIR}" \
    --herds web-stack \
    --branch master \
    --once \
    --quadlet-dir "${QUADLET_DIR}"

# Verify the file was updated.
grep -q "updated=true" "${QUADLET_DIR}/web-stack/nginx.container" || fail "quadlet not updated"
pass "quadlet file updated"

# --- Test 3: Remove from manifest ---
echo ""
echo "=== Test 3: Remove quadlet from manifest ==="
cd "${REPO_DIR}"

cat > herds/web.yaml << 'EOF'
apiVersion: v1alpha1
kind: Herd
name: web-stack
quadlets: []
EOF

git add herds/web.yaml
git commit -m "remove nginx from manifest"

"${HERD}" sync \
    --repo "${REPO_DIR}" \
    --herds web-stack \
    --branch master \
    --once \
    --quadlet-dir "${QUADLET_DIR}"

# Verify the file was removed.
[ ! -f "${QUADLET_DIR}/web-stack/nginx.container" ] || fail "nginx.container should be removed"
pass "quadlet file removed"

# Give systemd a moment to stop.
sleep 2

# Verify the service is no longer active.
if systemctl --user is-active nginx.service 2>/dev/null; then
    fail "nginx.service should not be active"
fi
pass "nginx.service stopped"

echo ""
echo "=== All e2e tests passed ==="
