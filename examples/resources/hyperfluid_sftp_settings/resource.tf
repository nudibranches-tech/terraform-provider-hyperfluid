# Publish the organization's SFTP front on the platform's SFTP gateway.
resource "hyperfluid_sftp_settings" "this" {
  exposure = "tcp_route"
}

# What to hand to a partner: where to connect and the host keys to pin.
output "sftp_endpoint" {
  value = hyperfluid_sftp_settings.this.zones[0].endpoint
}

output "sftp_host_keys" {
  value = hyperfluid_sftp_settings.this.zones[0].host_key_fingerprints
}
