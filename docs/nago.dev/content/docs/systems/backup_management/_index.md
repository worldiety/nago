---
title: Backup Management
---

Backup Management saves the data directory of the application into a zip file and restores it. It also exports and
replaces the master key, which encrypts sensitive stores such as sessions and secrets.

![Backup and restore](backup.webp)

## Enable

```go
backups := std.Must(cfg.BackupManagement()) // application.BackupManagement
```

`cfg.StandardSystems()` enables Backup Management. It has the fields `UseCases backup.UseCases` and
`Pages uibackup.Pages` with the path `BackupAndRestore`.

## Backup

A backup is a zip file with the manifest `nago-backup.json` and every file of the data directory below `data/`. The
application keeps working meanwhile:

- The entity stores are copied at one moment, like after a crash at that moment, also while they compact.
- Each file store is copied at a moment of its own: its index at that moment and every file the index refers to.
- Each engine instance of an open [ndb](/docs/concepts/persistence/#ndb-event-streams-and-time-series) database is
  copied at a moment of its own: a message store with every message written before it, a time series database with
  all its columns at that moment, also the points, which only the memory holds.
- Every other file is copied as it is, e.g. logs of the scheduler or an ndb database, which is not open.

An application registers a directory of its own, whose files only it can copy consistently, e.g. a SQLite database,
with `cfg.AddBackupSource(backup.Source{Dir: "my-db", Copy: …})`, typically while configuring: the backup copies it
after the sources of Nago at a moment of its own and copies no file of that directory as it is.

The backup leaves out the entries of the data directory which belong to the installation and not to its data: the
master key `.masterkey`, the temporary files in `tmp`, the commands of the admin tool in `adm` and the directory of
the restores `restore`. It keeps only the names of the files in memory, thus it also works for databases with
millions of entries. The entity stores, the file stores and the ndb databases are copied one after the other, each
at a moment of its own, thus a file, which an entry refers to and which is replaced meanwhile, may be missing. The
entity stores come first, so that a cursor of a consumer, which an entity store keeps, is never ahead of its message
store.

While a message store of ndb is copied, its `DeleteType`, `DeleteSeq` and `RebuildTimeIndex` wait; writers wait only
for the moment of each copy. A database outside of the data directory is not part of the backup.

## Restore

A restore never changes the data of a running application:

1. The page uploads a backup. The server checks it and unpacks it into `restore/staging` beside the data. It rejects
   a backup of the former format with an `index.json`, a backup of a newer version, entries which would leave the
   directory or are no regular files, and a backup which does not fit on the disk. The page shows when and by which
   application the backup has been written, and warns, if it comes from another application.
2. After the confirmation, the application shuts down and starts again, see
   [Configuration and deployment](/docs/concepts/deployment/#running-as-a-systemd-service).
3. Before anything opens a file of the data directory, the start moves the data into `restore/previous` and the
   unpacked backup into its place. It keeps the master key, `tmp` and `adm`. A crash in between leaves a state,
   which the next start completes.
4. Once the application has started, the former data is removed in the background. Until then, it stays in
   `restore/previous`, e.g. if the restored data cannot be opened.

All data is replaced, also stores which are not part of the backup. The sessions of the backup replace the current
ones, thus users may have to log in again.

To restore without the page, e.g. after a total loss, copy the data directory of the backup, i.e. the entries
below `data/` of the zip file, into an empty data directory and start the application.

## Master key

The master key is read from the environment variable `NAGO_MASTER_KEY` (64 hex characters). Without it, Nago
generates a key and stores it in the file `.masterkey` in the data directory. A backup does not contain the
master key: encrypted stores stay encrypted and can only be restored with the same key. Keep the key in a
safe place, separate from the backups.

## Use cases

| Use case           | Description                                                                                         |
|--------------------|-----------------------------------------------------------------------------------------------------|
| `Backup`           | Writes a zip file with the data directory. Encrypted stores stay encrypted.                         |
| `Restore`          | Checks a backup, unpacks it beside the data and returns what it holds as `backup.Staged`.           |
| `FindStaged`       | Returns the unpacked backup, which waits for `ApplyRestore` or `DiscardRestore`.                    |
| `ApplyRestore`     | Lets the next start replace the data by the unpacked backup and restarts the application.          |
| `DiscardRestore`   | Removes the unpacked backup.                                                                        |
| `ExportMasterKey`  | Returns the master key as hex.                                                                      |
| `ReplaceMasterKey` | Writes a new master key into `.masterkey`; it takes effect after a restart.                         |

`backup.AsBackupFile` wraps `Backup` into a downloadable file named `backup_<time>.zip`.

## Derived stores

A derived store holds data which its owner derives from other stores, e.g. an index, see
[Persistence](/docs/concepts/persistence/#derived-stores). The backup copies it with the other entity stores at the
same moment, thus it fits the restored data like after a crash.

## Permissions

| Permission                      | Allows to                  |
|---------------------------------|----------------------------|
| `nago.backup.backup`            | create backups             |
| `nago.backup.restore`           | restore backups            |
| `nago.backup.masterkey.export`  | export the master key      |
| `nago.backup.masterkey.replace` | replace the master key     |

## UI

The page `admin/backup-and-restore` creates and restores backups and manages the master key. The admin center
shows the card *Backup und Wiederherstellung* in the group *System*.
