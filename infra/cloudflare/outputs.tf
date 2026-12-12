output "tunnel_id" {
  value = cloudflare_zero_trust_tunnel_cloudflared.yoububl.id
}

# The connector token. `just tunnel up` writes it into the local cluster;
# production will write it to Secrets Manager here instead (as pryr).
output "tunnel_token" {
  value     = data.cloudflare_zero_trust_tunnel_cloudflared_token.yoububl.token
  sensitive = true
}
