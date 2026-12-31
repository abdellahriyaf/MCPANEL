# Backblaze B2: protecting the cloud copy

Not tested on a real account. Check Backblaze's current pages before relying on it.

1. Lifecycle: on the bucket, choose "Keep all versions". Other choices can erase the hidden old versions.
2. Object Lock (stops old versions being erased for a set time):
   Buckets > your bucket > "Object Lock: Disabled" > Enable. Then set a default retention, for example Governance, 30 days.
   - It cannot be switched off again. Retention can be 1 to 3,000 days.
   - Enabling alone protects nothing; the default retention is needed. It does not protect files uploaded earlier.
   - No extra fee, but locked files are stored and charged.
3. Application key without delete: give only `listBuckets`, `listFiles`, `readFiles`, `writeFiles`, limited to this bucket.
   Do not give `deleteFiles`, `bypassGovernance` or `writeBucketRetentions`.
   The website's "Read and Write" choice may include delete; the B2 command-line tool lets you choose each capability.
4. After a change, press upload once and check that it finishes.

Pages: https://www.backblaze.com/docs/cloud-storage-object-lock and
https://www.backblaze.com/bb/docs/cloud-storage-enable-object-lock-or-a-legal-hold-on-an-existing-bucket
