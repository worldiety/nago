// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package drive

import (
	"bytes"
	"context"
	"crypto/sha3"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/xslices"
	"go.wdy.de/nago/pkg/xtime"
)

func NewPut(mutex *sync.Mutex, bus events.Bus, repo Repository, blobs blob.Store, rdb *rebac.DB) Put {
	return newPut(newDirectories(mutex, bus, repo, rdb), blobs)
}

func newPut(dirs *directories, blobs blob.Store) Put {
	return func(subject auth.Subject, parent FID, name string, src io.Reader, opts PutOptions) error {
		// validate the name before doing any (potentially expensive) blob transfer. The name is the
		// authoritative file name within the parent directory.
		if err := ValidateName(name); err != nil {
			return err
		}

		// the same is checked again below, but without any permission, nothing should be transferred at all
		dir, err := dirs.load(parent)
		if err != nil {
			return err
		}

		if err := checkWrite(subject, dir); err != nil {
			return err
		}

		// very important: keep this store-lock order. We must keep performance up. What follows the store
		// is quite constant performance-wise, however the store itself depends on the actual client transfer speed.
		// A slow upload from a single client must never block anything else and must be therefore always
		// without any locks.
		info, err := storeBlob(blobs, name, src)
		if err != nil {
			return fmt.Errorf("cannot store blob: %w", err)
		}

		info.OriginalFilename = opts.OriginalFilename
		if !opts.Modified.IsZero() {
			info.Modified = xtime.UnixMilliseconds(opts.Modified.UnixMilli())
		}

		e := &entry{
			subject: subject,
			name:    name,
			apply: func(parentFile File, existing option.Opt[File]) (File, bool, error) {
				return applyPut(subject, parentFile, name, existing, info, opts)
			},
		}
		defer func() {
			// also after a panic
			if e.err != nil {
				deleteBlob(blobs, info.Blob)
			}
		}()

		dirs.enter(parent, e)
		return e.err
	}
}

func checkWrite(subject auth.Subject, dir File) error {
	if !dir.CanWrite(subject) {
		return fmt.Errorf("cannot write to parent file: %s: %w", dir.ID, user.PermissionDeniedErr)
	}

	return nil
}

// applyPut returns the file with its new version, which has to be saved.
func applyPut(subject auth.Subject, parent File, name string, existing option.Opt[File], info FileInfo, opts PutOptions) (file File, changed bool, err error) {
	if err := checkWrite(subject, parent); err != nil {
		return File{}, false, err
	}

	now := xtime.Now()
	if existing.IsSome() {
		file = existing.Unwrap()
		if file.IsDir() {
			return File{}, false, fmt.Errorf("a directory has the same name: %s: %w", file.ID, os.ErrExist)
		}
	} else {
		file = File{
			ID:       data.RandIdent[FID](),
			FileMode: opts.Mode.Perm(),
			Owner:    opts.Owner,
			Group:    opts.Group,
			Parent:   parent.ID,
		}

		if file.Owner == "" {
			file.Owner = parent.Owner
		}

		if file.Group == "" {
			file.Group = parent.Group
		}

		if opts.Mode == 0 {
			file.FileMode = parent.FileMode.Perm()
		}

		file.AuditLog = xslices.Wrap[LogEntry](LogEntry{Created: option.Pointer(&Created{
			Owner:    file.Owner,
			Group:    file.Group,
			FileMode: file.FileMode,
			ByUser:   subject.ID(),
			Time:     now,
		})})
	}

	// the name argument is authoritative for the file name within the parent directory. OriginalFilename
	// remains a pure metadata hint about the uploaded source and does not drive the directory entry name.
	file.Filename = name
	file.FileInfo = option.Some(info)
	file.AuditLog = file.AuditLog.Append(LogEntry{VersionAdded: option.Pointer(&VersionAdded{
		SourceHint: opts.SourceHint,
		FileInfo:   info,
		ByUser:     subject.ID(),
		Time:       now,
	})})

	return file, true, nil
}

// storeBlob stores the content of the file with the given name and returns what is known about it.
func storeBlob(store blob.Store, name string, src io.Reader) (FileInfo, error) {
	key := data.RandIdent[string]()
	if ok, err := store.Exists(context.Background(), key); ok || err != nil {
		if err == nil {
			err = os.ErrExist
		}

		return FileInfo{}, fmt.Errorf("cannot use the blob key %s: %w", key, err)
	}

	// The content may have come from far away, so it is inspected on its way.
	hash := sha3.New256()
	head := &headWriter{}
	size, err := blob.Write(store, key, io.TeeReader(src, io.MultiWriter(hash, head)))
	if err != nil {
		return FileInfo{}, err
	}

	return FileInfo{
		Blob:     BID(key),
		Sha3H256: Sha3H256(hex.EncodeToString(hash.Sum(nil))),
		Size:     size,
		MimeType: mimeType(store, key, name, head.buf.Bytes()),
	}, nil
}

func deleteBlob(store blob.Store, id BID) {
	if err := store.Delete(context.Background(), string(id)); err != nil {
		slog.Error("failed to cleanup transient blob", "blob", id, "err", err)
	}
}

// headWriter keeps the first bytes, which are enough for [http.DetectContentType].
type headWriter struct {
	buf bytes.Buffer
}

func (w *headWriter) Write(p []byte) (int, error) {
	if missing := 512 - w.buf.Len(); missing > 0 {
		w.buf.Write(p[:min(missing, len(p))])
	}

	return len(p), nil
}
