# Cocoon

Cocoon is a PDS implementation in Go.

## Quick Start with Docker Compose

### Prerequisites

- Docker and Docker Compose installed
- A domain name pointing to your server (for automatic HTTPS)
- Ports 80 and 443 open in i.e. UFW

### Installation

1. **Clone the repository**
   ```bash
   git clone https://github.com/haileyok/cocoon.git
   cd cocoon
   ```

2. **Create your configuration file**
   ```bash
   cp .env.example .env
   ```

3. **Edit `.env` with your settings**

   Required settings:
   ```bash
   COCOON_DID="did:web:your-domain.com"
   COCOON_HOSTNAME="your-domain.com"
   COCOON_CONTACT_EMAIL="you@example.com"
   COCOON_RELAYS="https://bsky.network"

   # Generate with: openssl rand -hex 16
   COCOON_ADMIN_PASSWORD="your-secure-password"

   # Generate with: openssl rand -hex 32
   COCOON_SESSION_SECRET="your-session-secret"
   ```

4. **Start the services**
   ```bash
   # Pull pre-built image from GitHub Container Registry
   docker-compose pull
   docker-compose up -d
   ```

   Or build locally:
   ```bash
   docker-compose build
   docker-compose up -d
   ```

   **For PostgreSQL deployment:**
   ```bash
   # Add POSTGRES_PASSWORD to your .env file first!
   docker-compose -f docker-compose.postgres.yaml up -d
   ```

5. **Get your invite code**

   On first run, an invite code is automatically created. View it with:
   ```bash
   docker-compose logs create-invite
   ```

   Or check the saved file:
   ```bash
   cat keys/initial-invite-code.txt
   ```

   **IMPORTANT**: Save this invite code! You'll need it to create your first account.

6. **Monitor the services**
   ```bash
   docker-compose logs -f
   ```

### What Gets Set Up

The Docker Compose setup includes:

- **init-keys**: Automatically generates cryptographic keys (rotation key and JWK) on first run
- **cocoon**: The main PDS service running on port 8080
- **create-invite**: Automatically creates an initial invite code after Cocoon starts (first run only)
- **caddy**: Reverse proxy with automatic HTTPS via Let's Encrypt

### Data Persistence

The following directories will be created automatically:

- `./keys/` - Cryptographic keys (generated automatically)
  - `rotation.key` - PDS rotation key
  - `jwk.key` - JWK private key
  - `initial-invite-code.txt` - Your first invite code (first run only)
- `./data/` - SQLite database and blockstore
- Docker volumes for Caddy configuration and certificates

### Optional Configuration

#### Database Configuration

By default, Cocoon uses SQLite which requires no additional setup. For production deployments with higher traffic, you can use PostgreSQL:

```bash
# Database type: sqlite (default) or postgres
COCOON_DB_TYPE="postgres"

# PostgreSQL connection string (required if db-type is postgres)
# Format: postgres://user:password@host:port/database?sslmode=disable
COCOON_DATABASE_URL="postgres://cocoon:password@localhost:5432/cocoon?sslmode=disable"

# Or use the standard DATABASE_URL environment variable
DATABASE_URL="postgres://cocoon:password@localhost:5432/cocoon?sslmode=disable"
```

For SQLite (default):
```bash
COCOON_DB_TYPE="sqlite"
COCOON_DB_NAME="/data/cocoon/cocoon.db"
```

> **Note**: When using PostgreSQL, database backups to S3 are not handled by Cocoon. Use `pg_dump` or your database provider's backup solution instead.

#### Backups and Restore Rehearsal

Set `COCOON_BACKUP_DIR=/private/backups/cocoon` (or `--backup-dir`) for
hourly local SQLite snapshots, independently of S3. Provision this directory
beforehand with owner-only access (mode 0700); Cocoon does not create it or change
existing directory permissions. With neither a local
directory nor S3 backups enabled, there is **no built-in backup schedule**.
Snapshots use `VACUUM INTO`, are synced and atomically published with mode
0600, and include database-held account signing keys and SQLite blob payloads.
S3 backups stream the snapshot from disk; they do not buffer the whole database.
One process performs backups serially. A failed S3 upload retains a completed
local snapshot when local backups are enabled, without recording full success.

Backups run on startup if the last successful backup is missing or more than
an hour old, then hourly. Inspect logs and `last-backup.txt` in the local backup
directory (working directory for S3-only backups). An incomplete S3 backup
configuration disables the schedule even if a local directory is configured.
Monitor free disk space and copy snapshots off-host with encryption and access
controls. Automatic pruning is deliberately absent: define retention only after
verifying a restore, and never expose snapshots through a public bucket/CDN.

A database snapshot is **not a complete recovery bundle**. Securely preserve
the PDS rotation-key file, JWK file, session secret, configuration, DPoP nonce
secret, and independently held recovery keys. Back up S3 blob objects separately,
including historical key layouts; the database contains only their metadata.
Keep the exact binary/image version and its configuration with the recovery plan.

Rehearse with disposable identities first. Copy a snapshot into a fresh isolated
directory, open it with SQLite and require `PRAGMA integrity_check` to return
`ok`; verify account keys, repository heads/blocks and representative blobs.
Restore external keys/configuration and S3 payloads into isolated destinations.
Block outbound network access before starting restored data, disable Spaces and
KEM backfill, and test sign-in, repository export and blob reads locally. Those
flags alone do not isolate a restored PDS. Do not run two copies of a real
identity, publish PLC changes, or switch traffic as part of a rehearsal.
For an actual restore, stop the PDS first and preserve its old database **and
WAL/SHM files together** before selecting the verified snapshot; never mix old
WAL files with a restored database. Production restore/cutover requires a separate
operator decision.

#### Listener Configuration

`COCOON_ADDR` (or `--addr`) selects the HTTP listener. By default it is the TCP address `:8080`. To serve on a Unix domain socket instead, prefix the path with `unix:` — this replaces the TCP listener rather than adding to it, which is useful when a reverse proxy runs on the same host:

```bash
COCOON_ADDR="unix:/run/cocoon/cocoon.sock"
```

The socket's parent directory must exist and be writable, and the reverse proxy must have permission to connect to the socket. A stale socket left behind by an unclean shutdown is replaced on startup. A socket that is still in use and an existing regular file at the path are errors.

> **Note**: The bundled Docker Compose files set `COCOON_ADDR` to `:8080` and proxy and health-check over TCP. To use a socket there, override `COCOON_ADDR`, share a socket directory between the Cocoon and Caddy containers, point Caddy at `unix//path/to/socket`, and change the health check.

#### Handle Domains

By default, handles live under the hostname (`alice.your-domain.com`). To use a separate domain for handles:

```bash
# Comma-separated, each starting with a dot (default: .<hostname>)
COCOON_HANDLE_DOMAINS=".example.social"
```

> **Note**: The bundled Caddyfiles cover the hostname and `*.<hostname>`. For another handle domain, add it to the site address (`*.example.social`) and point a wildcard DNS record for it at the server.

> **Note**: Handles are verified over HTTPS at `https://<handle>/.well-known/atproto-did`, so each handle domain needs a wildcard DNS record pointing at the server, including the default `*.<hostname>`. The bundled Docker Compose files don't pass `COCOON_HANDLE_DOMAINS` through; add it to the `cocoon` service's `environment` when you set it.

#### SMTP Email Settings
```bash
COCOON_SMTP_USER="your-smtp-username"
COCOON_SMTP_PASS="your-smtp-password"
COCOON_SMTP_HOST="smtp.example.com"
COCOON_SMTP_PORT="587"
COCOON_SMTP_EMAIL="noreply@example.com"
COCOON_SMTP_NAME="Cocoon PDS"
```

#### Blob Upload Limit

`com.atproto.repo.uploadBlob` accepts at most 300 MiB (314,572,800 bytes) per
file by default, including requests without a Content-Length header. This
matches the limit the official PDS installer configures, which leaves room for
video uploads forwarded by the video service. Set `COCOON_BLOB_UPLOAD_LIMIT` or `--blob-upload-limit`
to a positive byte count to change it; zero uses the default and negative values
are rejected. Larger uploads return `BlobTooLarge`. This setting does not apply
to Spaces uploads or repository imports.

Uploads spool to temporary files before persistence, so provision temporary disk
space for concurrent uploads. SQLite blob metadata and parts commit together.
S3 uploads reserve a durable payload charge before PUT. A failed or uncertain
PUT or metadata commit retains the charge and any object: automatic cleanup
could otherwise delete a concurrent successful upload. Retrying the same
DID/CID in the same storage namespace reuses its charge.

#### Tracked Blob-Payload Quotas

New payload admission defaults to **5 GiB per DID** and **100 GiB per database**.
Set `COCOON_BLOB_ACCOUNT_QUOTA_BYTES` / `--blob-account-quota-bytes` and
`COCOON_BLOB_SERVER_QUOTA_BYTES` / `--blob-server-quota-bytes` to positive byte
counts to change those limits. Zero selects the default; negative values are
invalid. Lowering limits does not delete existing payloads. Reusing an existing
same-DID/CID payload in a proven storage namespace remains possible at or above
the limit. Unbound legacy S3 metadata requires backfill before reuse; it cannot
prove that the currently configured bucket contains the payload. All writers
must run the quota-aware version with consistent limits for the database-wide
admission guarantee to hold.

Unreferenced uploads count immediately. Charges are unique per DID, CID and
storage namespace; changing an S3 endpoint, region or bucket is a separate
namespace. SQLite charges end only when the payload is transactionally deleted.
**S3 charges survive record/account deletion, metadata GC, failed uploads and
restarts. Deleting records or accounts does not reclaim that S3 quota.** There
is no automatic refund or object-reclamation command; failed attempts can consume
capacity even when no object was ultimately stored. Raise limits only after
reviewing actual storage capacity and the retention policy below.

Account exhaustion returns HTTP 400 `BlobQuotaExceeded`; database-wide exhaustion
returns HTTP 503 `BlobStorageFull`. Incomplete or unknown legacy accounting
returns HTTP 503 `BlobQuotaNotReady`. These errors do not promise a retry time.
Reads and imports of record references remain available without charging missing
payloads; upload requests do not perform account-wide S3 inventory scans.

Existing databases with blobs need an explicit, resumable accounting backfill.
Using the same database settings and the **original S3 storage configuration**,
run `cocoon blob-quota-backfill --batch 100` repeatedly until its JSON reports
`Complete: true`. Each invocation inventories at most 100 metadata rows and
probes at most 100 unknown objects, sequentially, with five-second per-operation
deadlines and no SDK retries. SQLite sizes come from stored parts. S3 probes
honor canonical and legacy nested keys. Missing objects, permission failures and
other unknown sizes remain unresolved, not zero; any unknown size blocks new
payload growth under the database-wide quota. The command does not delete objects
or modify identities. Its `Unknown` count also includes legacy storage namespaces
not yet bound to the supplied original S3 configuration, even if their byte size
is already known. Rehearse the migration on a disposable copy first.

These are **logical tracked-payload quotas, not physical disk or bucket limits**.
They exclude repository blocks/records, indexes, event logs, WAL/free pages,
concurrent temporary upload/import data, backups, legacy duplicate payload copies,
S3 versions and extra nested copies, externally written objects, and objects whose
metadata disappeared before accounting was introduced. Monitor and provision
those separately; the ledger cannot reconstruct an absent historical inventory.

#### Signing Key Reservations

`com.atproto.server.reserveSigningKey` accepts JSON bodies up to 150 KiB, matching
the reference PDS's JSON limit, and validates the optional DID. There is no
dedicated key-generation rate limit. Unlike the reference PDS, Cocoon caps stored
reservations at 10,000 per database. At capacity, new reservations return HTTP 503;
existing reservations for a DID remain reusable.

Reservations for a DID do not expire or get evicted: a migration may already have
published the key. Failed account creation retains the reservation; successful
creation removes only the consumed key after an identical account copy is stored.
This protects keys but means abandoned reservations for a DID can fill the pool and
block new migrations. Account creation only uses reservations made for a DID, so
reservations made without one expire after 24 hours, and at capacity the oldest of
them is removed to make room. SQLite and PostgreSQL coordinate the capacity check across processes;
all writers must run this version for that bound to hold. These limits do not
apply to Spaces KEM key reservations.

The reference PDS can apply a shared IP limit of 3,000 requests per five minutes.
Cocoon does not currently have that server-wide limiter; these reservation
controls do not provide equivalent request-rate protection.

#### Public Blob Listings and Index Upgrade

`com.atproto.sync.listBlobs` lists distinct files referenced by public records,
including references whose payload has not arrived yet during migration. Unused
uploads and Space-only files are excluded. Pages use ascending CID cursors,
default to 500 entries and accept limits from 1 to 1,000. Restart an in-progress
listing without its old timestamp cursor after upgrading. This deployment retains
revision filtering with `since`: references last written after that commit are
included, along with legacy references whose historical revision is unknown.

The first startup builds a persistent public-reference index before accepting
traffic. Allow extra startup time and database space for large accounts. Progress
commits in batches of 2,048 records; a failed upgrade resumes at the last completed
batch. Malformed legacy records stop startup with the affected account in the
error rather than serving an incomplete list. Stop other database writers during
the upgrade and take a database backup before starting this version. The index
records the repository revision it matches. Older versions do not maintain it, so
if one runs after this version and changes an account's records, the next startup
of this version finds the revision mismatch and rebuilds that account's index
before serving. Normal listings do not take a repository write lock, and uploads
no longer rescan all public records.

#### S3 Storage

Cocoon supports S3-compatible storage for both database backups (SQLite only) and blob storage (images, videos, etc.):

```bash
# Enable S3 backups (SQLite databases only - hourly backups)
COCOON_S3_BACKUPS_ENABLED=true

# Enable S3 for blob storage (images, videos, etc.)
# When enabled, blobs are stored in S3 instead of the database
COCOON_S3_BLOBSTORE_ENABLED=true

# S3 configuration (works with AWS S3, MinIO, Cloudflare R2, etc.)
COCOON_S3_REGION="us-east-1"
COCOON_S3_BUCKET="your-bucket"
COCOON_S3_ENDPOINT="https://s3.amazonaws.com"
COCOON_S3_ACCESS_KEY="your-access-key"
COCOON_S3_SECRET_KEY="your-secret-key"

# Optional: CDN/public URL for blob redirects
# When set, com.atproto.sync.getBlob redirects to this URL instead of proxying
COCOON_S3_CDN_URL="https://cdn.example.com"
```

**Blob Storage Options:**
- `COCOON_S3_BLOBSTORE_ENABLED=false` (default): Blobs stored in the database
- `COCOON_S3_BLOBSTORE_ENABLED=true`: Blobs stored in S3 bucket under `blobs/{did}/{cid}`

**Blob Serving Options:**
- Without `COCOON_S3_CDN_URL`: Blobs are proxied through the PDS server
- With `COCOON_S3_CDN_URL`: `getBlob` returns a 302 redirect to `{CDN_URL}/blobs/{did}/{cid}`

**Retention and access policy:** ordinary record/account deletion and reference
garbage collection do not delete S3 objects. Once blob metadata is removed,
`getBlob` for an existing active account returns `BlobNotFound` without a
redirect. This is not remote erasure or immutable retention: an already known
public bucket/CDN URL, cached response, or downloaded copy can remain accessible.
Failed uploads also retain their charge and any object rather than risk deleting
another successful publication. This can leave charged orphan objects or charges
for objects that never arrived. No automatic S3 cleanup or quota refund is performed.
There is no automatic general S3 orphan collector or indefinite-retention guarantee.

Use a **private bucket with no public CDN URL** when access must follow PDS
checks, particularly for Spaces attachments. Do not make a bucket public merely
to enable redirects: the same configured bucket may also contain database
backups with private keys. Any deliberately public distribution must expose only
intended public content and must never expose backup prefixes or private blobs.
Cocoon does not configure bucket policies, version retention, or CDN caches.

Do not apply an age-only expiry rule to `blobs/`: old objects may still be
referenced, and backups may need objects no longer present in the current DB.
Before manual reclamation, stop writers, preserve a recoverable object inventory
and database snapshot, reconcile public and Spaces references plus required
backup history, and account for legacy nested keys and object versions. Reclamation
of objects or charges, retention-policy changes and CDN purges are explicit
operator actions; none is performed by an ordinary record deletion.

#### Outbound proxy requests

Requests forwarded to AppViews, chat services and feed generators must use public destinations. Cocoon blocks private and loopback addresses, including DNS answers and redirect targets, and refuses HTTPS-to-HTTP redirects. Service credentials are removed for the rest of a redirect chain once it changes scheme, host or port.

These requests connect directly, ignoring `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`. Private-network AppViews are not supported. The configured PLC directory is separate and unchanged. The fork retains its stricter proxy timeouts: 10 seconds for response headers and 30 seconds for the whole request.

#### Lexicon lookups

OAuth permission-set and Spaces type lookups fetch identity documents and lexicon records directly, without environment proxies. Public fetches require HTTPS, a DNS hostname and port 443; private addresses are blocked even when returned by DNS or reached through a redirect. Identity-document redirects are not followed. Each HTTP request has a ten-second timeout and a 2 MiB response limit, with a thirty-second limit for the full lookup.

Lexicon records must be returned by `com.atproto.sync.getRecord` with a signed repository commit and an inclusion proof for the requested record. Cocoon checks the signature against the authority's DID signing key, verifies the record's content and NSID, and bounds proof decoding. Unsigned `com.atproto.repo.getRecord` responses are no longer accepted. A valid proof authenticates a published record; it does not establish that the record is the latest version.

The configured PLC directory remains trusted for direct DID-document requests, so a local PLC still works. This exception does not extend to redirects or the PDS endpoints listed in its documents. Lexicons hosted on private, HTTP, IP-literal or custom-port PDS endpoints cannot be resolved.

#### PLC Directory

Cocoon uses the public PLC directory (`https://plc.directory`) to create, update, and resolve `did:plc` identities. You can point it at a different directory, such as a local PLC instance for integration testing, so that test accounts are never registered with the real directory:

```bash
COCOON_PLC_URL="http://localhost:2582"
```

> **Warning**: Accounts created against a non-default PLC directory only exist in that directory and will not be resolvable by the wider network. Leave this unset for production deployments.

#### YubiKeys

Accounts can turn on two-factor sign-in with an authenticator app or a YubiKey from `/account/2fa`. To let people add a YubiKey just by touching it, get a free client ID and API key from [Yubico](https://upgrade.yubico.com/getapikey/) and set:

```bash
COCOON_YUBICO_CLIENT_ID="12345"
COCOON_YUBICO_API_KEY="base64-secret-key-from-yubico"
```

YubiKey codes are then checked with Yubico's YubiCloud service at `api.yubico.com`. If it can't be reached, YubiKey sign-in fails until it's back; authenticator codes and backup codes still work.

Without these settings, a YubiKey must first have a slot programmed with a secret key that the server stores (the setup page gives the `ykman` command).

#### Alpine based image

The default image is based on Debian. You can use the Alpine-based image if you prefer.

> [!NOTE]
> Currently, we do not have pre-built Alpine-based image on the GitHub Container Registry. You have to build them locally.

In the compose file, replace every `dockerfile: Dockerfile` by `dockerfile: Dockerfile.alpine`, e.g.
```yml
services:
  cocoon:
    build:
      context: .
      dockerfile: Dockerfile.alpine
```

You can also build the image locally with
```bash
docker build -f Dockerfile.alpine -t cocoon:alpine .
```

### Management Commands

Create an invite code:
```bash
docker exec cocoon-pds /cocoon create-invite-code --uses 1
```

Reset a user's password:
```bash
docker exec cocoon-pds /cocoon reset-password --did "did:plc:xxx"
```

### Updating

```bash
docker-compose pull
docker-compose up -d
```

## Implemented Endpoints

> [!NOTE]
Just because something is implemented doesn't mean it is finished. Tons of these are returning bad errors, don't do validation properly, etc. I'll make a "second pass" checklist at some point to do all of that.

### Identity

- [x] `com.atproto.identity.getRecommendedDidCredentials`
- [x] `com.atproto.identity.requestPlcOperationSignature`
- [x] `com.atproto.identity.resolveHandle`
- [x] `com.atproto.identity.signPlcOperation`
- [x] `com.atproto.identity.submitPlcOperation`
- [x] `com.atproto.identity.updateHandle`

### Repo

- [x] `com.atproto.repo.applyWrites`
- [x] `com.atproto.repo.createRecord`
- [x] `com.atproto.repo.putRecord`
- [x] `com.atproto.repo.deleteRecord`
- [x] `com.atproto.repo.describeRepo`
- [x] `com.atproto.repo.getRecord`
- [x] `com.atproto.repo.importRepo` (Works "okay". Use with extreme caution.)
- [x] `com.atproto.repo.listRecords`
- [x] `com.atproto.repo.listMissingBlobs`

### Server

- [x] `com.atproto.server.activateAccount`
- [x] `com.atproto.server.checkAccountStatus`
- [x] `com.atproto.server.confirmEmail`
- [x] `com.atproto.server.createAccount`
- [x] `com.atproto.server.createInviteCode`
- [x] `com.atproto.server.createInviteCodes`
- [x] `com.atproto.server.deactivateAccount`
- [x] `com.atproto.server.deleteAccount`
- [x] `com.atproto.server.deleteSession`
- [x] `com.atproto.server.describeServer`
- [ ] `com.atproto.server.getAccountInviteCodes`
- [x] `com.atproto.server.getServiceAuth`
- ~~[ ] `com.atproto.server.listAppPasswords`~~ - not going to add app passwords
- [x] `com.atproto.server.refreshSession`
- [x] `com.atproto.server.requestAccountDelete`
- [x] `com.atproto.server.requestEmailConfirmation`
- [x] `com.atproto.server.requestEmailUpdate`
- [x] `com.atproto.server.requestPasswordReset`
- [x] `com.atproto.server.reserveSigningKey`
- [x] `com.atproto.server.resetPassword`
- ~~[] `com.atproto.server.revokeAppPassword`~~ - not going to add app passwords
- [x] `com.atproto.server.updateEmail`

### Sync

- [x] `com.atproto.sync.getBlob`
- [x] `com.atproto.sync.getBlocks`
- [x] `com.atproto.sync.getLatestCommit`
- [x] `com.atproto.sync.getRecord`
- [x] `com.atproto.sync.getRepoStatus`
- [x] `com.atproto.sync.getRepo`
- [x] `com.atproto.sync.listBlobs`
- [x] `com.atproto.sync.listRepos`
- ~~[ ] `com.atproto.sync.notifyOfUpdate`~~ - BGS doesn't even have this implemented lol
- [x] `com.atproto.sync.requestCrawl`
- [x] `com.atproto.sync.subscribeRepos`

`listBlobs?since=<revision>` lists current public-record blob references whose
record was last written after that commit revision, including references whose
payload has not arrived yet. Updating a record counts even if its blob is unchanged;
deleted references are not listed. Imports assign all imported records the new
destination commit revision. Legacy records without tracked revision history are
included conservatively until rewritten or deleted, so incremental callers may
receive older CIDs again. CID ordering, deduplication, and cursors still apply.

### Spaces (permissioned data, alpha)

Cocoon implements the ATProto Spaces alpha. See [docs/spaces.md](docs/spaces.md).

Set `COCOON_SPACES_ENABLED=false` (or `--spaces-enabled=false` before `run`)
to disable all Spaces namespaces and background notification retries. Spaces
remain enabled by default. Disabled methods return 404 instead of falling through
to the XRPC proxy. Migrations still run while disabled, including the November
alpha's conversion of legacy policy/member tables and removal of obsolete
notification registrations. This switch does not control automatic PLC KEM-key
backfill or account key creation.

Automatic KEM-key publication follows upstream and is **enabled by default**.
`COCOON_SPACES_MIGRATION` replaces `COCOON_KEM_BACKFILL_ENABLED`, which is no longer
read. Set it to `disabled` to pause publication or `complete` once all account
keys are published. The publisher can send signed PLC operations and firehose
identity events. Rehearse with disposable identities and isolated networking;
a copied database with real keys and network access is not an isolated test.

- [x] `com.atproto.space.createRecord`, `putRecord`, `deleteRecord`, `applyWrites`, `clearRecords`
- [x] `com.atproto.space.getRecord`, `listRecords`, `listRepoOps`, `getLatestCommit`, `getRepo`, `listSpaces`
- [x] `com.atproto.space.getBlob`, `listBlobs`
- [x] `com.atproto.space.getDelegationToken`, `authorizeSpaceSync`, `notifyCredentialsRevoked`
- [x] `com.atproto.space.notifyRepoUpdate`, `listWriters`, `removeWriter`
- [x] `com.atproto.space.createSpace`, `getSpace`, `updateSpace`, `deleteSpace`
- [x] `com.atproto.space.exportSpaceMeta`, `importSpaceMeta`, `importRepo`
- [x] `com.atproto.memberspace.putMembers`, `removeMembers`, `listMembers`

### Other

- [x] `com.atproto.label.queryLabels`
- [x] `com.atproto.moderation.createReport` (Note: this should be handled by proxying, not actually implemented in the PDS)
- [x] `app.bsky.actor.getPreferences`
- [x] `app.bsky.actor.putPreferences`

## License

This project is licensed under MIT license. `server/static/pico.css` is also licensed under MIT license, available at [https://github.com/picocss/pico/](https://github.com/picocss/pico/).
