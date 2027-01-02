# Encryption, recovery and signed versions

*Since 1.8.0.* Stream keys, tokens and passwords are encrypted, and there is always a way to get them back. All of it is in **System > Backups**, for administrators.

## Do this first

Press **Make the code** in **System > Backups** and keep the recovery code away from the server: on paper, or in a password manager. It takes a minute, and it is what opens everything if the server breaks. From the terminal it is `./openregia.sh recovery-code`.

The code is shown once. As long as the server works you can make another one whenever you like: the new one takes the place of the old one, which only goes on opening the backups made before.

## What is encrypted

In the database, and so in every backup:

- the keys and addresses of the [live videos](live-video.md), and the app secrets for their comments and viewers;
- the bots of [Telegram and Discord](calls.md), their sessions, and the [remote control](remote-control.md);
- the settings of the [integrations](notifications.md), with their tokens;
- the passwords of [external storages](storage.md), relays, the email server and the relay for the guests;
- the password of the broker of a [smart home](smart-home.md), and the addresses of the keys of a Stream Deck;
- the secrets of two-step verification.

The passwords of accounts and DJs were never stored in a readable form: only a hash is kept.

The rest of the database is not encrypted: playlists, statistics, messages, email addresses of the accounts. To hide those too, [encrypt the whole backup](#encrypt-the-whole-backup).

## The key

The secrets open with a key that OpenRegia makes at its first start. It is in a Docker volume of its own, `keys`, apart from the data and from the database. No backup contains it, so whoever gets hold of a backup or of a copy of the database cannot read the secrets.

It does not protect from somebody who can already run commands as an administrator on the server while OpenRegia works: a radio that goes live by itself must be able to open its own stream keys.

## If the server is lost

1. Install OpenRegia on the new server.
2. Restore the backup: `./openregia.sh restore FILE`. It asks for the recovery code, or for the backup password if you chose one.
3. That's all. Lives, bots and integrations start again.

You can also answer later: the radio plays anyway, a yellow line at the top says that some keys are locked, and **System > Backups** has a box for the code.

### Without the code

Music, playlists, schedule, statistics and accounts come back all the same. Only the list above stays locked: **I can't open them** erases those secrets, turns off what used them, and leaves you to type them again. Whoever used two-step verification signs in with one of the codes saved when it was turned on, or an administrator runs `./openregia.sh reset-password EMAIL`.

A backup that was encrypted as a whole does not open without the code, the password or the key. For this reason OpenRegia lets you turn that on only after you have made a way to open it.

## The backup password

It is optional: a second way to open the same things, for those who would rather remember three or four words than keep a code. It must have at least 12 characters, and be different from the one of your account.

## Encrypt the whole backup

**System > Backups > Encrypt the whole backup.** The file ends with `.tar.gz.age`, and nothing in it can be read, not even the names of the songs. Useful when backups go to a [storage](storage.md) that belongs to somebody else.

It opens by itself on this server, and elsewhere with the recovery code or the backup password. It does not need OpenRegia: with the key downloaded from **System > Backups**, the free program [age](https://age-encryption.org) (1.3 or later) opens it too.

```bash
age -d -i openregia.key BACKUP.tar.gz.age > backup.tar.gz
```

The backup that `./openregia.sh update` makes before an update follows the same choice.

## Change the key

If somebody may have seen the key, press **Change the key**. Everything is encrypted again with a new one, you get a new recovery code, and the backup password goes on working. The old key stays on the server only to open the backups made before. If somebody saw your stream keys too, change those on the platforms: they are not OpenRegia's to change.

## Standby server

A [standby server](standby-server.md) receives the key from the main one, closed with the pairing code, so it can go live in its place. Recovery code and password are the same on both, and are changed on the main one.

## Signed versions

GitHub builds and signs every version, from 1.8.0 on. The signature says which repository, which procedure and which version it comes from. `./openregia.sh install` and `update`, and the button in the control panel, check it before starting anything. If it is not right, nothing is installed and the version you have goes on playing.

The check uses [Cosign](https://docs.sigstore.dev), downloaded for the occasion (about 70 MB) and then removed, and needs to reach the servers of Sigstore. If they do not answer and you do not want to wait, `./openregia.sh update --unsigned` skips it.

To check an image by hand:

```bash
cosign verify ghcr.io/branchscope/openregia:1.8.0 \
  --certificate-identity https://github.com/BranchScope/openregia/.github/workflows/image.yml@refs/tags/v1.8.0 \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Going back to a version before 1.8

Versions before 1.8 cannot read encrypted secrets. To go back, install the old version and restore the backup that the update to 1.8 left in the `backups` folder.

## For the curious

| What | How |
|---|---|
| Secrets in the database | XChaCha20-Poly1305, with a random nonce for each one. The name of the table and of the column is part of the check, so a value moved somewhere else does not open. |
| Key | An age identity that also resists quantum computers (ML-KEM-768 with X25519). The key of the database is derived from it with HKDF-SHA256. |
| Recovery code | 130 random bits, plus two characters that catch typing mistakes. |
| Backup password | Argon2id: 64 MiB of memory, 3 passes. |
| Encrypted backup | The age v1 format. A file that was cut or changed is refused before anything is touched. |
| Signatures | Sigstore, without a private key that could be stolen. |

The algorithms come from the Go project and from [age](https://github.com/FiloSottile/age), not from us. The code that puts them together is in [`backend/internal/vault`](../backend/internal/vault).

The settings `KEY_DIR` (the folder of the key) and `RECOVERY_CODE` (for a restore without a person at the keyboard) are environment variables, for those who install without `openregia.sh`. Without `KEY_DIR` the key is in the folder `secret` of the data.
