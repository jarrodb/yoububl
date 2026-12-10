variable "account_id" {
  description = "Cloudflare account that holds the zone and the tunnel."
  type        = string
  default     = "b1ccbc4ab93e1f4361ba17d30d877916"
}

variable "zone" {
  type    = string
  default = "yoububl.com"
}

variable "zone_id" {
  type    = string
  default = "57c1d98a9bcda9f3b08742a948b2d3e0"
}

variable "namespace" {
  description = "Kubernetes namespace yoububl runs in; cloudflared reaches the api and web Services there."
  type        = string
  default     = "yoububl"
}

variable "service_port" {
  description = "Port of the api and web Services (api.service.port, web.service.port)."
  type        = number
  default     = 8080
}
