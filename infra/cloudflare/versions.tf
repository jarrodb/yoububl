terraform {
  required_version = ">= 1.10.0"

  required_providers {
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.28"
    }
  }

  # Local state until infra/aws exists, then the S3 backend in its bucket
  # (as pryr). The path is outside the repo: the state holds the tunnel
  # secret. `just tunnel up` passes it.
  backend "local" {}
}

# Reads CLOUDFLARE_API_TOKEN (~/.local/secrets/yoububl/cloudflare.env).
provider "cloudflare" {}
