data "hyperfluid_image_signatures" "release" {
  digests = ["sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"]
}

output "release_is_signed" {
  value = data.hyperfluid_image_signatures.release.signatures[0].signed
}
