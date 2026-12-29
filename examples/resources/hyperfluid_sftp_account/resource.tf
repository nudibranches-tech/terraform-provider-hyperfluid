data "hyperfluid_environment" "default" {
  name = "default"
}

resource "hyperfluid_bucket" "inbox" {
  env  = data.hyperfluid_environment.default.id
  name = "partner-inbox"
}

# A partner that may only drop files into its own directory of the bucket.
resource "hyperfluid_sftp_account" "partner" {
  env    = data.hyperfluid_environment.default.id
  login  = "acme"
  bucket = hyperfluid_bucket.inbox.full_name
  prefix = "acme/"
  access = "upload_only"

  authorized_keys = [
    {
      public_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleExampleExampleExampleExampleExampleExa"
      label      = "acme transfer host"
    },
  ]
}
