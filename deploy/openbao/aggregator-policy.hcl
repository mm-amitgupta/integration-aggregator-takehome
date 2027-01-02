# Least privilege for the aggregator service. No read on servers (secrets are
# write-only anyway), no delete, no list, nothing outside the oauth2 mount.
path "oauth2/servers/*" {
  capabilities = ["create", "update"]
}
path "oauth2/auth-code-url" {
  capabilities = ["create", "update"]
}
path "oauth2/creds/*" {
  capabilities = ["create", "update", "read"]
}
