# Local Development with Tilt
# Prerequisites: kind cluster (just kind), installed by `just up` or `just tilt`
# Usage: just tilt (or just up)
#
# Installs the cluster operators, the Auth0 mock and moto, then deploys
# yoububl with local values. Operators are cluster-scoped and idempotent.

load('ext://helm_resource', 'helm_resource')
load('ext://namespace', 'namespace_create')
load('ext://dotenv', 'dotenv')

if os.path.exists('.env'):
    dotenv()

# Read here as well as by just, so a version added while Tilt runs applies on
# the next Tiltfile reload. Keys already set (`CNPG_VERSION=1.30.3 just up`,
# .env) win.
for line in str(read_file('dev/versions.env')).splitlines():
    line = line.strip()
    if line and not line.startswith('#') and '=' in line:
        key, value = line.split('=', 1)
        if not os.getenv(key):
            os.putenv(key, value)

# Versions come only from dev/versions.env; no defaults, fail loud if unset.
def require_env(key):
    value = os.getenv(key)
    if not value:
        fail('%s is not set; run via just (loads dev/versions.env) or export it' % key)
    return value

# Fixed: this repo only ever addresses its own cluster.
PROJECT = 'yoububl'
NAMESPACE = 'yoububl'
DOMAIN_DEV = 'yoububl.test'

CILIUM_VERSION = require_env('CILIUM_VERSION')
CERT_MANAGER_VERSION = require_env('CERT_MANAGER_VERSION')
CNPG_VERSION = require_env('CNPG_VERSION')
CNPG_RELEASE_BRANCH = 'release-%s' % '.'.join(CNPG_VERSION.split('.')[:2])
GATEWAY_API_VERSION = require_env('GATEWAY_API_VERSION')

allow_k8s_contexts('kind-%s' % PROJECT)

# `tilt up --context` scopes only Tilt's own client. Local commands (kubectl,
# helm, patch-coredns.sh) read KUBECONFIG, so point them at a kubeconfig that
# contains only the kind cluster; they can never reach another context.
KUBECONFIG_PATH = os.path.join(config.main_dir, 'dev', '.kubeconfig')
if PROJECT not in str(local('kind get clusters', quiet=True)).splitlines():
    fail("kind cluster '%s' not found; run `just kind` or `just up`" % PROJECT)
local('kind get kubeconfig --name %s > %s' % (PROJECT, KUBECONFIG_PATH), quiet=True)
os.putenv('KUBECONFIG', KUBECONFIG_PATH)
namespace_create(NAMESPACE)
update_settings(k8s_upsert_timeout_secs=300)

# ============================================================================
# CNI: Cilium, with Gateway API
# ============================================================================

local_resource(
    'setup-helm-repos',
    cmd='''
    helm repo add cilium https://helm.cilium.io/ 2>/dev/null || true
    helm repo update cilium
    kubectl apply --server-side --force-conflicts -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v%s/standard-install.yaml
    ''' % GATEWAY_API_VERSION,
    labels=['infrastructure'],
)

helm_resource(
    'cilium',
    'cilium/cilium',
    namespace='kube-system',
    flags=[
        '--version=%s' % CILIUM_VERSION,
        '--values=./dev/values/cilium.yaml',
        '--set=k8sServiceHost=%s-control-plane' % PROJECT,
    ],
    resource_deps=['setup-helm-repos'],
    labels=['infrastructure'],
)

local_resource(
    'cilium-ready',
    cmd='''
    echo "Waiting for Cilium pods..."
    kubectl wait --for=condition=Ready pod -l app.kubernetes.io/name=cilium-agent -n kube-system --timeout=300s
    kubectl wait --for=condition=Ready pod -l app.kubernetes.io/name=cilium-operator -n kube-system --timeout=300s
    kubectl wait --for=condition=Established crd/gateways.gateway.networking.k8s.io --timeout=60s
    kubectl wait --for=condition=Established crd/httproutes.gateway.networking.k8s.io --timeout=60s
    echo "Cilium ready"
    ''',
    resource_deps=['cilium'],
    labels=['infrastructure'],
)

local_resource(
    'gateway',
    cmd='kubectl apply -f ./dev/gateway.yaml',
    resource_deps=['cilium-ready'],
    labels=['infrastructure'],
)

local_resource(
    'coredns-patch',
    cmd='./dev/patch-coredns.sh',
    env={'DOMAIN_DEV': DOMAIN_DEV},
    resource_deps=['gateway'],
    labels=['infrastructure'],
)

# ============================================================================
# Operators (idempotent: always apply the pinned manifest, then wait)
# ============================================================================

local_resource(
    'cnpg-operator',
    cmd='''
    # Always apply: dev/versions.env stays authoritative on reused clusters.
    echo "Applying CNPG operator %s..."
    kubectl apply --server-side --force-conflicts -f https://raw.githubusercontent.com/cloudnative-pg/cloudnative-pg/%s/releases/cnpg-%s.yaml
    kubectl wait --for=condition=Available --timeout=300s deployment/cnpg-controller-manager -n cnpg-system
    ''' % (CNPG_VERSION, CNPG_RELEASE_BRANCH, CNPG_VERSION),
    resource_deps=['cilium-ready'],
    labels=['operators'],
)

local_resource(
    'cert-manager',
    cmd='''
    # Always apply: dev/versions.env stays authoritative on reused clusters.
    echo "Applying cert-manager %s..."
    kubectl apply --server-side --force-conflicts -f https://github.com/cert-manager/cert-manager/releases/download/v%s/cert-manager.yaml
    kubectl wait --for=condition=Available --timeout=300s deployment/cert-manager -n cert-manager
    kubectl wait --for=condition=Available --timeout=300s deployment/cert-manager-webhook -n cert-manager
    ''' % (CERT_MANAGER_VERSION, CERT_MANAGER_VERSION),
    resource_deps=['cilium-ready'],
    labels=['operators'],
)

# The dev CA and the gateway's certificate. Ready once both are issued: moto
# and the Auth0 mock are reached through the gateway, and the api trusts the CA.
local_resource(
    'certificates',
    cmd='''
    set -e
    for i in $(seq 1 30); do
        kubectl apply -f ./dev/certificates.yaml && break
        [ "$i" = 30 ] && exit 1
        sleep 2
    done
    kubectl wait --for=condition=Ready certificate/dev-ca certificate/yoububl-tls -n %s --timeout=180s
    ''' % NAMESPACE,
    resource_deps=['cert-manager'],
    labels=['infrastructure'],
)

# ============================================================================
# Dev services: local AWS (S3 on moto) and the Auth0 mock
# ============================================================================

# moto in the aws namespace; its post-install job creates the bucket. moto
# keeps state in memory: after a restart, `tilt trigger aws` creates it again.
helm_resource(
    'aws',
    './helm/aws',
    namespace='aws',
    flags=['--create-namespace', '--values=./helm/aws/values.yaml'],
    deps=['./helm/aws'],
    resource_deps=['gateway', 'certificates', 'coredns-patch'],
    labels=['dev-services'],
)

helm_resource(
    'auth',
    './helm/auth',
    namespace=NAMESPACE,
    flags=[
        '--values=./helm/auth/values.yaml',
        '--values=./helm/auth/values-local.yaml',
    ],
    deps=['./helm/auth'],
    resource_deps=['gateway', 'certificates', 'coredns-patch'],
    labels=['dev-services'],
)

# ============================================================================
# Application: yoububl
# ============================================================================

# .dockerignore does not apply to custom_build, so local build output is
# ignored here. The api image builds from api/ alone.
custom_build(
    'ghcr.io/jarrodb/yoububl/api',
    'docker buildx build --load -t $EXPECTED_REF -f ./api/Dockerfile ./api && kind load docker-image $EXPECTED_REF --name %s' % PROJECT,
    ['./api'],
    ignore=['api/bin', 'api/tmp', 'api/**/*_test.go'],
    skips_local_docker=True,
    disable_push=True,
)

# The web image builds from web/ alone (the API client is generated and
# committed). Output of `just e2e` would redeploy it mid-run otherwise.
custom_build(
    'ghcr.io/jarrodb/yoububl/web',
    'docker buildx build --load -t $EXPECTED_REF -f ./web/Dockerfile ./web && kind load docker-image $EXPECTED_REF --name %s' % PROJECT,
    ['./web'],
    ignore=['web/node_modules', 'web/dist', 'web/test-results', 'web/playwright-report', 'web/e2e', 'web/**/*.test.ts', 'web/**/*.test.tsx'],
    skips_local_docker=True,
    disable_push=True,
)

# `just tunnel up` writes dev/values-tunnel.yaml (gitignored) to run the
# cloudflared connector for yoububl.com here; `just tunnel down` removes it.
TUNNEL_VALUES = './dev/values-tunnel.yaml'
watch_file(TUNNEL_VALUES)
app_values = [
    '--values=./helm/yoububl/values.yaml',
    '--values=./helm/yoububl/values-local.yaml',
]
if os.path.exists(TUNNEL_VALUES):
    app_values.append('--values=' + TUNNEL_VALUES)

# api and work share the api image; the chart sets api.image only.
helm_resource(
    'yoububl',
    './helm/yoububl',
    namespace=NAMESPACE,
    flags=app_values,
    deps=['./helm/yoububl'],
    image_deps=[
        'ghcr.io/jarrodb/yoububl/api',
        'ghcr.io/jarrodb/yoububl/web',
    ],
    image_keys=[
        ('api.image.repository', 'api.image.tag'),
        ('web.image.repository', 'web.image.tag'),
    ],
    resource_deps=[
        'cnpg-operator',
        'cert-manager',
        'certificates',
        'coredns-patch',
        'auth',
        'aws',
    ],
    labels=['app'],
)
