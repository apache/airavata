-- Let an SSH credential carry an OpenSSH user certificate alongside its keypair.
-- is_certificate (added in 0003) has recorded whether a credential is certificate
-- based; this is the certificate itself. Existing rows are bare keypairs, so the column
-- is nullable and left empty. The DDL is what AutoMigrate emits for
-- SSHCredential.Certificate — see TestBaselineMigrationMatchesAutoMigrate.

ALTER TABLE "ssh_credentials" ADD COLUMN "certificate" text;
