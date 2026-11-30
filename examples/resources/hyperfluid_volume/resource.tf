data "hyperfluid_environment" "default" {
  name = "default"
}

# A data disk for a virtual machine. It can grow later, never shrink.
resource "hyperfluid_volume" "data" {
  env         = data.hyperfluid_environment.default.id
  name        = "web-data"
  description = "Uploads of the web front end"
  size_gib    = 50

  volume_backup = {
    enabled = true
  }
}
