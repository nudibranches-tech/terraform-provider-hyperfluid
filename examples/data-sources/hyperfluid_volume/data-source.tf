data "hyperfluid_environment" "default" {
  name = "default"
}

data "hyperfluid_volume" "data" {
  env  = data.hyperfluid_environment.default.id
  name = "web-data"
}
