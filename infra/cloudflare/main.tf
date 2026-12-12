# yoububl.com through a Cloudflare tunnel. Spec: docs/specs/2026-12-08-yoububl-rebuild-design.md
# (Deployment).
#
# cloudflared (the chart's tunnel) connects out with the token and sends
# /api/* and /m/* to the api Service and everything else to web, matching the
# local HTTPRoutes. Its connector runs wherever the chart runs with the
# tunnel enabled: the local cluster for demos, production later, the same
# tunnel either way. Records this module does not declare are left alone.

locals {
  service = { for s in ["api", "web"] : s => "http://${s}.${var.namespace}.svc.cluster.local:${var.service_port}" }
}

# --- Tunnel -------------------------------------------------------------------

resource "cloudflare_zero_trust_tunnel_cloudflared" "yoububl" {
  account_id = var.account_id
  name       = "yoububl"
  # Routing lives here, not in the cluster.
  config_src = "cloudflare"
}

resource "cloudflare_zero_trust_tunnel_cloudflared_config" "yoububl" {
  account_id = var.account_id
  tunnel_id  = cloudflare_zero_trust_tunnel_cloudflared.yoububl.id

  config = {
    ingress = [
      # helm/yoububl/templates/httproutes.yaml: /api and /m go to the api.
      {
        hostname = var.zone
        path     = "^/(api|m)(/|$)"
        service  = local.service.api
      },
      {
        hostname = var.zone
        service  = local.service.web
      },
      { service = "http_status:404" },
    ]
  }
}

data "cloudflare_zero_trust_tunnel_cloudflared_token" "yoububl" {
  account_id = var.account_id
  tunnel_id  = cloudflare_zero_trust_tunnel_cloudflared.yoububl.id
}

# --- DNS ----------------------------------------------------------------------

resource "cloudflare_dns_record" "apex" {
  zone_id = var.zone_id
  name    = var.zone
  type    = "CNAME"
  content = "${cloudflare_zero_trust_tunnel_cloudflared.yoububl.id}.cfargotunnel.com"
  proxied = true
  ttl     = 1
}

resource "cloudflare_dns_record" "www" {
  zone_id = var.zone_id
  name    = "www.${var.zone}"
  type    = "CNAME"
  content = var.zone
  proxied = true
  ttl     = 1
}

# --- Edge rules ---------------------------------------------------------------

resource "cloudflare_ruleset" "redirects" {
  zone_id = var.zone_id
  name    = "yoububl redirects"
  kind    = "zone"
  phase   = "http_request_dynamic_redirect"

  rules = [{
    description = "www to the apex"
    expression  = "(http.host eq \"www.${var.zone}\")"
    action      = "redirect"
    action_parameters = {
      from_value = {
        status_code           = 301
        preserve_query_string = true
        target_url = {
          expression = "concat(\"https://${var.zone}\", http.request.uri.path)"
        }
      }
    }
  }]
}

# cloudflared talks HTTP to the Services, so HTTPS is enforced at the edge.
resource "cloudflare_zone_setting" "always_use_https" {
  zone_id    = var.zone_id
  setting_id = "always_use_https"
  value      = "on"
}
