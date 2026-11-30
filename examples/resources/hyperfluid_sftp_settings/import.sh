# An organization has one SFTP settings object, so the import id is not used:
# any value imports the settings of the provider's organization.
terraform import hyperfluid_sftp_settings.this organization
