# Development Commands
# Usage: just <recipe>

set shell := ["bash", "-uc"]
set dotenv-load
set dotenv-filename := "dev/versions.env"

# This repo addresses only its own kind cluster; there is no override.
project_name := "yoububl"
namespace := "yoububl"
kube_context := "kind-" + project_name

# Every recipe, and the tools it calls (kubectl, kind, helm, tilt), uses a
# kubeconfig that holds only kind-yoububl, never the user's own.
export KUBECONFIG := justfile_directory() / "dev" / ".kubeconfig"

domain_dev := "yoububl.test"

# Each kind cluster on this host binds 80 and 443 on its own address. yoububl
# takes 172.31.255.228 on vlan255 so other machines on the LAN can reach it.
# `just up <ip>` (or YOUBUBL_LISTEN) picks another address at cluster creation.
default_listen := env_var_or_default("YOUBUBL_LISTEN", "172.31.255.228")

# The host address the running cluster bound for 443, empty when it is down.
bound_listen := `docker port yoububl-control-plane 443/tcp 2>/dev/null | head -n1 | cut -d: -f1 || true`

# Where recipes and Playwright reach the gateway: the address the cluster
# bound, unless overridden.
gateway_ip := env_var_or_default("YOUBUBL_GATEWAY_IP", if bound_listen != "" { bound_listen } else { default_listen })

# Tilt API port. The pryr (10350), mdm, and other Tilts hold other ports.
tilt_port := env_var_or_default("TILT_PORT", "10364")

# Default: show help
default:
    @echo "yoububl: Development Commands"
    @echo ""
    @echo "Usage:"
    @echo "  just check         # Verify required tools"
    @echo "  just up [listen]   # Create cluster + tilt (default {{default_listen}})"
    @echo "  just kind          # Create kind cluster"
    @echo "  just tilt          # Start Tilt (live dev, port {{tilt_port}})"
    @echo "  just down          # Teardown Tilt + delete namespace"
    @echo "  just down clean    # Teardown + delete kind cluster"
    @echo "  just test [go|web|all]"
    @echo "  just lint [go|web|helm|tofu|all]"
    @echo "  just e2e [args]    # Playwright against https://{{domain_dev}}"
    @echo "  just gen           # OpenAPI document, then the web client"
    @echo "  just hosts [ip]    # Add *.{{domain_dev}} to /etc/hosts"
    @echo "  just cert [trust|extract|show]  # Dev-CA ops"
    @echo "  just status        # Cluster status"
    @echo ""
    @echo "Domain: {{domain_dev}} (dev)"

# Verify required tools are installed
check:
    #!/usr/bin/env bash
    set -euo pipefail

    TOOLS=("just" "kind" "helm" "kubectl" "docker" "tilt" "go" "node" "npm")
    MISSING=()

    for tool in "${TOOLS[@]}"; do
        # web/ needs Node 24 or later (package.json engines).
        if [[ "$tool" == node ]] && command -v node &>/dev/null; then
            major=$(node -p 'process.versions.node.split(".")[0]')
            (( major >= 24 )) || { MISSING+=("node>=24 (have $(node --version))"); }
            continue
        fi
        command -v "$tool" &>/dev/null || MISSING+=("$tool")
    done

    # `kind load docker-image` needs the kind release that published the
    # node image (dev/versions.env).
    if command -v kind &>/dev/null; then
        have=$(kind version | awk '{print $2}')
        [[ "$(printf '%s\nv0.31.0\n' "$have" | sort -V | head -n1)" == v0.31.0 ]] \
            || MISSING+=("kind>=v0.31.0 (have $have)")
    fi

    [[ ${#MISSING[@]} -eq 0 ]] && echo "All required tools installed" && exit 0

    echo "Missing: ${MISSING[*]}"
    echo ""

    PKG_MGR=""
    [[ "$OSTYPE" == "darwin"* ]] && PKG_MGR="brew"
    [[ -f /etc/debian_version ]] && PKG_MGR="apt"

    if [[ "$PKG_MGR" == "brew" ]]; then
        for tool in "${MISSING[@]}"; do
            echo "  brew install ${tool%% *}"
        done
    elif [[ "$PKG_MGR" == "apt" ]]; then
        echo "  sudo apt-get update"
        for tool in "${MISSING[@]}"; do
            case "${tool%% *}" in
                just) echo "  curl --proto '=https' --tlsv1.2 -sSf https://just.systems/install.sh | bash -s -- --to /usr/local/bin" ;;
                kind) echo "  curl -Lo ./kind https://kind.sigs.k8s.io/dl/latest/kind-linux-amd64 && chmod +x ./kind && sudo mv ./kind /usr/local/bin/kind" ;;
                helm) echo "  curl https://raw.githubusercontent.com/helm/helm/main/scripts/get-helm-3 | bash" ;;
                kubectl) echo "  sudo apt-get install -y kubectl" ;;
                docker) echo "  sudo apt-get install -y docker.io" ;;
                tilt) echo "  curl -fsSL https://raw.githubusercontent.com/tilt-dev/tilt/master/scripts/install.sh | bash" ;;
                go) echo "  sudo apt-get install -y golang" ;;
            esac
        done
    else
        echo "  Manual install required: ${MISSING[*]}"
    fi
    exit 1

# Context safety check: the only cluster this repo addresses is kind-yoububl.
_context-guard:
    #!/usr/bin/env bash
    set -euo pipefail
    if [[ "{{kube_context}}" != "kind-yoububl" ]]; then
        echo "SAFETY CHECK FAILED: context '{{kube_context}}' is not kind-yoububl"
        exit 1
    fi

# Rewrite dev/.kubeconfig from kind so it always points at this cluster.
_ensure-context:
    #!/usr/bin/env bash
    set -euo pipefail
    if ! kind get clusters 2>/dev/null | grep -qx "{{project_name}}"; then
        echo "ERROR: kind cluster '{{project_name}}' not found. Run: just kind"
        exit 1
    fi
    kind get kubeconfig --name {{project_name}} > "$KUBECONFIG"

# An empty listen keeps whatever address an existing cluster bound. Kind fixes
# port bindings at creation, so another address needs `just down clean` first.
_ensure-cluster listen="": _context-guard
    #!/usr/bin/env bash
    set -euo pipefail
    if kind get clusters 2>/dev/null | grep -qx "{{project_name}}"; then
        bound="{{bound_listen}}"
        if [[ -n "{{listen}}" && -n "$bound" && "{{listen}}" != "$bound" ]]; then
            echo "ERROR: cluster '{{project_name}}' is bound on $bound, not {{listen}}."
            echo "Kind cannot rebind ports. Run: just down clean && just up {{listen}}"
            exit 1
        fi
        just _ensure-context
        exit 0
    fi
    listen="{{listen}}"; listen="${listen:-{{default_listen}}}"
    echo "Creating kind cluster '{{project_name}}' (ports bound on $listen)..."
    # KUBECONFIG is dev/.kubeconfig, so kind writes the context there and
    # leaves the user's kubeconfig and current context alone.
    sed -e "s|__LISTEN__|$listen|g" -e "s|__NODE_IMAGE__|$KIND_NODE_IMAGE|g" ./dev/kind-config.yaml \
        | kind create cluster --name {{project_name}} --config -
    just _ensure-context

# Create kind cluster (idempotent)
kind:
    #!/usr/bin/env bash
    set -euo pipefail

    just _ensure-cluster

    kubectl --context {{kube_context}} cluster-info >/dev/null

    echo ""
    echo "Cluster ready: kind-{{project_name}}"
    echo "Next: just tilt"

# Start Tilt for live development
tilt: _context-guard _ensure-context
    #!/usr/bin/env bash
    set -euo pipefail

    echo "Starting Tilt on port {{tilt_port}}..."
    echo "Access: https://{{domain_dev}} (just hosts, just cert trust)"
    echo ""

    export TILT_PORT={{tilt_port}}
    tilt up --port "$TILT_PORT" --context {{kube_context}}

# Full local environment: cluster + tilt
up listen="":
    #!/usr/bin/env bash
    set -euo pipefail
    just _ensure-cluster "{{listen}}"
    echo ""
    just tilt

# Usage: just down [clean]
# Teardown: Tilt resources, then the namespace (clean: the cluster)
down clean="":
    #!/usr/bin/env bash
    set -euo pipefail

    just _context-guard

    echo "Tearing down..."

    export TILT_PORT={{tilt_port}}
    # Tilt's API server is gone after Ctrl+C on `just up`, so tear down
    # whenever the cluster exists rather than only when a session is live.
    if command -v tilt &>/dev/null && kind get clusters 2>/dev/null | grep -qx "{{project_name}}"; then
        just _ensure-context
        set -a; source dev/versions.env; set +a
        echo "Stopping Tilt resources..."
        tilt down --context {{kube_context}}
    fi

    if [[ "{{clean}}" == "clean" ]]; then
        echo "Deleting kind cluster '{{project_name}}'..."
        kind delete cluster --name {{project_name}}
    else
        kubectl --context {{kube_context}} delete namespace {{namespace}} --ignore-not-found=true
    fi

# Usage: just test [go|web|all]
# Run tests
test target="all":
    #!/usr/bin/env bash
    set -euo pipefail

    case "{{target}}" in
        go)
            just _test-go
            ;;
        web)
            just _test-web
            ;;
        all)
            echo "=== Running all tests ==="
            just _test-go
            just _test-web
            echo "=== Done ==="
            ;;
        *)
            echo "Unknown target: {{target}}"
            echo "Usage: just test [go|web|all]"
            exit 1
            ;;
    esac

# Postgres comes from testcontainers, so Docker must be running.
_test-go:
    #!/usr/bin/env bash
    set -euo pipefail
    [[ -f api/go.mod ]] || { echo "Skipping Go tests: api/ not present yet"; exit 0; }
    echo "Testing Go (api)..."
    cd api && go test -race -count=1 ./...

_test-web: _web-deps
    #!/usr/bin/env bash
    set -euo pipefail
    [[ -f web/package.json ]] || { echo "Skipping web tests: web/ not present yet"; exit 0; }
    echo "Testing web..."
    cd web && npm test

# Install web's pinned dependencies when the lockfile changed.
_web-deps:
    #!/usr/bin/env bash
    set -euo pipefail
    [[ -f web/package-lock.json ]] || exit 0
    cd web
    if [[ ! -f node_modules/.package-lock.json ]] || [[ package-lock.json -nt node_modules/.package-lock.json ]]; then
        npm ci --no-audit --no-fund
    fi

# Usage: just lint [go|web|helm|tofu|all]
# Run linters
lint target="all":
    #!/usr/bin/env bash
    set -euo pipefail

    case "{{target}}" in
        go)
            just _lint-go
            ;;
        web)
            just _lint-web
            ;;
        helm)
            just _lint-helm
            ;;
        tofu)
            just _lint-tofu
            ;;
        all)
            echo "=== Linting all ==="
            just _lint-helm
            just _lint-go
            just _lint-tofu
            just _lint-web
            echo "=== Done ==="
            ;;
        *)
            echo "Unknown target: {{target}}"
            echo "Usage: just lint [go|web|helm|tofu|all]"
            exit 1
            ;;
    esac

# The production values render only with the account values the wrapper sets,
# so they go through helm/yoububl/ci/values-prod.yaml.
_lint-helm:
    #!/usr/bin/env bash
    set -euo pipefail
    echo "Linting Helm charts..."
    y=./helm/yoububl
    helm lint "$y" -f "$y/values.yaml" -f "$y/values-local.yaml"
    helm lint "$y" -f "$y/values.yaml" -f "$y/ci/values-prod.yaml"
    helm lint ./helm/auth -f ./helm/auth/values.yaml -f ./helm/auth/values-local.yaml
    helm lint ./helm/aws -f ./helm/aws/values.yaml
    helm template yoububl "$y" -f "$y/values.yaml" -f "$y/values-local.yaml" >/dev/null
    helm template yoububl "$y" -f "$y/values.yaml" -f "$y/ci/values-prod.yaml" >/dev/null
    helm template auth ./helm/auth -f ./helm/auth/values.yaml -f ./helm/auth/values-local.yaml >/dev/null
    helm template aws ./helm/aws -f ./helm/aws/values.yaml >/dev/null
    echo "Helm lint passed"

_lint-web: _web-deps
    #!/usr/bin/env bash
    set -euo pipefail
    [[ -f web/package.json ]] || { echo "Skipping web lint: web/ not present yet"; exit 0; }
    echo "Linting web..."
    cd web
    npm run lint
    npm run typecheck
    echo "Web lint passed"

# Formatting and validation only: no backend, no credentials. Nothing to
# check until infra/ exists (phase 6).
_lint-tofu:
    #!/usr/bin/env bash
    set -euo pipefail
    [[ -d infra ]] || { echo "Skipping OpenTofu lint: infra/ not present yet"; exit 0; }
    echo "Linting OpenTofu..."
    tf() { if command -v tofu >/dev/null; then tofu "$@"; else nix shell nixpkgs#opentofu -c tofu "$@"; fi; }
    tf fmt -check -recursive infra
    # Every root and module: each has a versions.tf.
    for root in $(find infra -name versions.tf -not -path '*/.terraform/*' -exec dirname {} \; | sort); do
        tf -chdir="$root" init -backend=false -input=false >/dev/null
        tf -chdir="$root" validate -no-color >/dev/null || { echo "validate failed: $root"; exit 1; }
    done
    echo "OpenTofu lint passed"

# The pinned golangci-lint image, the same one CI runs.
_lint-go:
    #!/usr/bin/env bash
    set -euo pipefail
    [[ -f api/go.mod ]] || { echo "Skipping Go lint: api/ not present yet"; exit 0; }
    echo "Linting Go (api, docker)..."
    docker run --rm \
        -v "$(pwd)/api:/app" \
        -w /app \
        "$GOLANGCI_LINT_IMAGE" \
        golangci-lint run ./...

# Playwright against the running cluster (`just up`) and the Auth0 mock.
# Chromium maps *.{{domain_dev}} to the gateway address itself and ignores the
# dev CA, so neither hosts entries nor `just cert trust` are needed. It runs in
# its own image (browsers and their system libraries included) on the host
# network, so the browser reaches the gateway address. web/playwright.config.ts
# reads YOUBUBL_WEB_URL and YOUBUBL_GATEWAY_IP.
# Usage: just e2e [playwright args]
# Playwright against the running cluster
e2e *args: _context-guard _web-deps
    #!/usr/bin/env bash
    set -euo pipefail
    [[ -f web/package.json ]] || { echo "web/ not present yet"; exit 1; }
    want="${PLAYWRIGHT_IMAGE#*:v}"; want="${want%%-*}"
    have=$(node -p "require('./web/node_modules/@playwright/test/package.json').version" 2>/dev/null || true)
    [[ -z "$have" || "$have" == "$want" ]] \
        || echo "WARNING: @playwright/test is $have but PLAYWRIGHT_IMAGE is $want (dev/versions.env)"
    # Accounts that submit and report must be a day old. The container cannot
    # run kubectl, so the aged e2e account is backdated here, on the host
    # (see e2e-age). A missing account is skipped: its spec creates it, and the
    # next run finds it aged.
    # e2eaged is the Funnies spec's submitter, e2eauthor the moderation spec's (a day's three
    # submissions each, cleared here), and e2emod the moderator, whose report weighs 3.
    for handle in ${E2E_AGED_HANDLE:-e2eaged} ${E2E_AGED_AUTHOR:-e2eauthor} ${E2E_AGED_MODERATOR:-e2emod}; do
        just e2e-age "$handle" 48 || echo "e2e-age: skipped $handle"
    done
    docker run --rm --network host --ipc host \
        --add-host {{ domain_dev }}:{{ gateway_ip }} --add-host auth.{{ domain_dev }}:{{ gateway_ip }} \
        --user "$(id -u):$(id -g)" -e HOME=/tmp \
        -v "$PWD/web:/work" -w /work \
        -e YOUBUBL_GATEWAY_IP={{gateway_ip}} -e YOUBUBL_WEB_URL=https://{{domain_dev}} \
        -e E2E_AGED_HANDLE="${E2E_AGED_HANDLE:-e2eaged}" \
        -e E2E_AGED_AUTHOR="${E2E_AGED_AUTHOR:-e2eauthor}" \
        -e E2E_AGED_MODERATOR="${E2E_AGED_MODERATOR:-e2emod}" \
        "$PLAYWRIGHT_IMAGE" npx playwright test {{args}}

# Backdate an e2e account's creation by HOURS (never forward), so it passes
# the 24-hour minimum age for submitting and reporting, and clear its
# submissions, so each run has all three of the day's submissions to spend.
# For the local test database only. Runs on the host
# against the kind cluster's database only (_context-guard); an account that
# does not exist yet is left alone. The Playwright container cannot reach
# kubectl, which is why this is a recipe and not a spec step.
# Usage: just e2e-age HANDLE [HOURS]
e2e-age handle hours="48": _context-guard
    #!/usr/bin/env bash
    set -euo pipefail
    [[ "{{handle}}" =~ ^[A-Za-z0-9_]{3,20}$ ]] || { echo "e2e-age: not a handle: {{handle}}" >&2; exit 1; }
    [[ "{{hours}}" =~ ^[0-9]{1,4}$ ]] || { echo "e2e-age: not a number of hours: {{hours}}" >&2; exit 1; }
    out=$(kubectl --context {{kube_context}} -n {{namespace}} exec -i db-1 -c postgres -- \
        psql -U postgres -d yoububl -v ON_ERROR_STOP=1 -v h="{{handle}}" -v n="{{hours}}" -tA <<'SQL'
    UPDATE users SET created_at = least(created_at, now() - make_interval(hours => :n))
    WHERE lower(handle) = lower(:'h') RETURNING 'aged ' || handle;
    WITH cleared AS (
        DELETE FROM submissions
        WHERE submitter_id IN (SELECT id FROM users WHERE lower(handle) = lower(:'h')) RETURNING 1
    )
    SELECT 'cleared ' || count(*) || ' submissions' FROM cleared;
    SQL
    )
    if grep -q '^aged ' <<<"$out"; then
        grep '^aged \|^cleared ' <<<"$out"
    else
        echo "e2e-age: no account with the handle {{handle}} yet"
    fi

# CI runs this and fails on a diff.
# Regenerate the OpenAPI document from the Go declarations, then the web client
gen: _web-deps
    cd api && go run ./cmd/yoububl openapi -o openapi.yaml
    cd web && npm run gen

# yoububl.com through a Cloudflare tunnel whose connector runs in this
# cluster. `up` applies infra/cloudflare (tunnel, routes, DNS; extra args go
# to `tofu apply`, e.g. -auto-approve), stores the connector token as the
# cloudflare-tunnel Secret, and has Tilt run cloudflared. `down` stops the
# connector here; the tunnel and DNS stay for production. Reads
# CLOUDFLARE_API_TOKEN from ~/.local/secrets/yoububl/cloudflare.env; the
# state sits beside it, out of the repo.
# Serve yoububl.com from this cluster (up) or stop (down)
tunnel action="up" *args: _context-guard _ensure-context
    #!/usr/bin/env bash
    set -euo pipefail
    secrets="$HOME/.local/secrets/yoububl"
    values=./dev/values-tunnel.yaml
    case "{{action}}" in
        up)
            set -a; . "$secrets/cloudflare.env"; set +a
            tofu=(tofu)
            command -v tofu >/dev/null || tofu=(nix shell nixpkgs#opentofu -c tofu)
            "${tofu[@]}" -chdir=infra/cloudflare init -input=false -backend-config="path=$secrets/cloudflare.tfstate" >/dev/null
            "${tofu[@]}" -chdir=infra/cloudflare apply {{args}}
            token=$("${tofu[@]}" -chdir=infra/cloudflare output -raw tunnel_token)
            kubectl -n {{namespace}} create secret generic cloudflare-tunnel \
                --from-literal=token="$token" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
            printf 'tunnel:\n  enabled: true\n  replicas: 1\n  existingSecret: cloudflare-tunnel\n' > "$values"
            echo "Tunnel configured. Tilt now deploys cloudflared; https://yoububl.com answers once it connects."
            ;;
        down)
            rm -f "$values"
            echo "Tilt removes cloudflared; yoububl.com stops answering. Tunnel and DNS are kept."
            ;;
        *) echo "usage: just tunnel [up|down] [tofu apply args]"; exit 1 ;;
    esac

# Import a seed bundle (manifest.json, PNGs, previews; written by
# api/cmd/corpus) into the local cluster's database and bucket. Re-runnable.
# moto keeps the bucket in memory, so run it again after moto restarts.
# Load a seed bundle into the local cluster (--prune withdraws panels not in it)
seed dir *args: _context-guard _ensure-context
    #!/usr/bin/env bash
    set -euo pipefail
    dir=$(realpath "{{dir}}")
    test -f "$dir/manifest.json" || { echo "no manifest.json in $dir"; exit 1; }
    kubectl -n {{namespace}} port-forward svc/db-rw 15432:5432 >/dev/null 2>&1 &
    pf_db=$!
    kubectl -n aws port-forward svc/moto 15000:5000 >/dev/null 2>&1 &
    pf_s3=$!
    trap 'kill $pf_db $pf_s3 2>/dev/null || true' EXIT
    for port in 15432 15000; do
        timeout 30 bash -c "until (exec 3<>/dev/tcp/127.0.0.1/$port) 2>/dev/null; do sleep 0.2; done"
    done
    password=$(kubectl -n {{namespace}} get secret db-app -o jsonpath='{.data.password}' | base64 -d)
    user=$(kubectl -n {{namespace}} get secret db-app -o jsonpath='{.data.username}' | base64 -d)
    dbname=$(kubectl -n {{namespace}} get secret db-app -o jsonpath='{.data.dbname}' | base64 -d)
    cd api && \
        YOUBUBL_DATABASE_URL="postgres://$user:$password@127.0.0.1:15432/$dbname?sslmode=require" \
        YOUBUBL_S3_BUCKET=yoububl-local YOUBUBL_S3_ENDPOINT=http://127.0.0.1:15000 \
        AWS_REGION=us-east-2 AWS_ACCESS_KEY_ID=test AWS_SECRET_ACCESS_KEY=test \
        go run ./cmd/yoububl seed {{args}} "$dir"

# Cert ops: extract / trust the local dev CA so *.{{domain_dev}} is trusted by
# the host without -k. `trust` installs the CA into the host's system trust
# store (macOS Keychain or Linux update-ca-certificates), or prints the Nix
# config on NixOS. Subcommands: trust, extract (write to disk), show (print).
# Dev-CA ops: trust, extract, show
cert action="trust":
    #!/usr/bin/env bash
    set -euo pipefail
    case "{{action}}" in
        trust)
            just _cert-extract /tmp/yoububl-dev-ca.crt
            if [[ -f /etc/NIXOS ]]; then
                mkdir -p "$HOME/.local/share/yoububl"
                cp /tmp/yoububl-dev-ca.crt "$HOME/.local/share/yoububl/dev-ca.crt"
                echo "NixOS manages the trust store. Add to your system config and rebuild:"
                echo "  security.pki.certificateFiles = [ $HOME/.local/share/yoububl/dev-ca.crt ];"
            elif [[ "$OSTYPE" == "darwin"* ]]; then
                sudo security add-trusted-cert -d -r trustRoot \
                    -k /Library/Keychains/System.keychain /tmp/yoububl-dev-ca.crt
                echo "Trusted dev CA in the macOS System keychain."
            elif [[ -f /etc/debian_version ]]; then
                sudo cp /tmp/yoububl-dev-ca.crt /usr/local/share/ca-certificates/yoububl-dev-ca.crt
                sudo update-ca-certificates
                echo "Trusted dev CA in the system trust store (update-ca-certificates)."
            elif [[ -f /etc/redhat-release ]]; then
                sudo cp /tmp/yoububl-dev-ca.crt /etc/pki/ca-trust/source/anchors/yoububl-dev-ca.crt
                sudo update-ca-trust
                echo "Trusted dev CA in the system trust store (update-ca-trust)."
                echo "Firefox and some browsers keep their own store; import /tmp/yoububl-dev-ca.crt there too if needed."
            else
                echo "Unrecognized OS: import /tmp/yoububl-dev-ca.crt into your OS/browser trust store manually."
                exit 1
            fi
            ;;
        extract)
            just _cert-extract /tmp/yoububl-dev-ca.crt
            echo "Wrote /tmp/yoububl-dev-ca.crt"
            ;;
        show)
            kubectl --context {{kube_context}} -n {{namespace}} get secret dev-ca-tls \
                -o jsonpath='{.data.ca\.crt}' | base64 -d | openssl x509 -noout -text
            ;;
        *)
            echo "Usage: just cert [trust|extract|show]"
            exit 1
            ;;
    esac

_cert-extract path:
    #!/usr/bin/env bash
    set -euo pipefail
    kubectl --context {{kube_context}} -n {{namespace}} get secret dev-ca-tls \
        -o jsonpath='{.data.ca\.crt}' | base64 -d > "{{path}}"
    [[ -s "{{path}}" ]] || { echo "ERROR: extracted cert is empty; is the cluster up?"; exit 1; }

# Usage: just hosts [ip]
# Add *.yoububl.test to /etc/hosts, pointed at the address `just up` bound
hosts ip=gateway_ip:
    #!/usr/bin/env bash
    set -euo pipefail
    names="{{domain_dev}} auth.{{domain_dev}} aws.{{domain_dev}}"
    if [[ -f /etc/NIXOS ]]; then
        echo "NixOS manages /etc/hosts. Add to your system config and rebuild:"
        printf '  networking.hosts."{{ip}}" = [ %s ];\n' "$(for h in $names; do printf '"%s" ' "$h"; done)"
        exit 0
    fi
    for h in $names; do
        if grep -qE "\b${h}\b" /etc/hosts; then
            echo "already present: $h"
        else
            echo "{{ip}} $h" | sudo tee -a /etc/hosts >/dev/null
            echo "added: $h"
        fi
    done

# Cluster status
status:
    #!/usr/bin/env bash
    set -euo pipefail
    just _context-guard
    kubectl --context {{kube_context}} -n kube-system get gateway public
    kubectl --context {{kube_context}} -n {{namespace}} get certificates
    kubectl --context {{kube_context}} -n {{namespace}} get pods
