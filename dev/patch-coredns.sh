#!/usr/bin/env bash
# Patches CoreDNS to resolve yoububl.test, auth.yoububl.test, and
# aws.yoububl.test (DOMAIN_DEV) inside the cluster via the Cilium gateway
# ClusterIP. The api reaches the Auth0 mock (JWKS) and moto (S3) by those
# hosts, as it reaches Auth0 and S3 in production.
set -euo pipefail

DOMAIN="${DOMAIN_DEV:-yoububl.test}"

echo "Waiting for cilium-gateway-public service..."
for _ in $(seq 1 30); do
    if kubectl get svc cilium-gateway-public -n kube-system &>/dev/null; then
        break
    fi
    sleep 2
done
kubectl get svc cilium-gateway-public -n kube-system  # fail fast if still missing

GW=$(kubectl get svc cilium-gateway-public -n kube-system \
    -o jsonpath='{.spec.clusterIP}')

echo "Patching CoreDNS: ${DOMAIN} -> ${GW}"

kubectl create configmap coredns -n kube-system --dry-run=client -o yaml \
    --from-literal=Corefile="$(cat <<COREFILE
.:53 {
    errors
    health {
       lameduck 5s
    }
    ready
    hosts {
       ${GW} ${DOMAIN}
       ${GW} auth.${DOMAIN}
       ${GW} aws.${DOMAIN}
       fallthrough
    }
    kubernetes cluster.local in-addr.arpa ip6.arpa {
       pods insecure
       fallthrough in-addr.arpa ip6.arpa
       ttl 30
    }
    prometheus :9153
    forward . /etc/resolv.conf {
       max_concurrent 1000
    }
    cache 30 {
       disable success cluster.local
       disable denial cluster.local
    }
    loop
    reload
    loadbalance
}
COREFILE
)" | kubectl apply -f -

kubectl rollout restart deployment/coredns -n kube-system
kubectl rollout status deployment/coredns -n kube-system --timeout=60s
echo "CoreDNS patched and restarted"
