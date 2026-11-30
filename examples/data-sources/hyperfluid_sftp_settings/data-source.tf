data "hyperfluid_sftp_settings" "this" {}

output "sftp_endpoint" {
  value = data.hyperfluid_sftp_settings.this.zones[0].endpoint
}
