// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package drive

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/worldiety/i18n"
	"github.com/worldiety/option"
	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/xslices"
	"go.wdy.de/nago/pkg/xtime"
	"go.wdy.de/nago/presentation/core"
)

// FID is a file identifier and unique through the entire drive.
type FID string

// BID is version identifier and identifies a specific blob.
type BID string
type FileInfo struct {
	OriginalFilename string   `json:"originalName,omitempty"` // OriginalFilename contains optionally the filename from the source, e.g. the name from the uploaded file
	Blob             BID      `json:"bid"`
	Sha3H256         Sha3H256 `json:"sha3"`
	Size             int64    `json:"size"` // in bytes
	MimeType         string   `json:"mime"` //e.g. video/mp4

	// Modified is the time of the last change of the source, e.g. of the file on the computer of the user, or zero.
	Modified xtime.UnixMilliseconds `json:"modified,omitempty"`
}

type ShareID string
type Share struct {
	ID          ShareID                `json:"id"`
	SharedUntil xtime.UnixMilliseconds `json:"sharedUntil"` // zero value means unlimited
	Algorithm   user.HashAlgorithm     `json:"algorithm,omitempty"`
	TokenHash   []byte                 `json:"tokenHash,omitempty"` // TokenHash is the derives password, the same limits apply as the for the normal token usage. See also [user.Password.TokenHash]
	Users       xslices.Slice[user.ID] `json:"users,omitempty"`     // may be empty, but if not the user must be authenticated and one of the denoted ones
	File        FID                    `json:"file,omitempty"`      // File refers to the shared object
	CanWrite    bool                   `json:"canWrite,omitempty"`  // ByDefault shares a read-only but can be changed to be mutated by others
}

func (s Share) Identity() ShareID {
	return s.ID
}

type ShareRepository data.Repository[Share, ShareID]

type Repository data.Repository[File, FID]

const (
	// FSDrive is the default name for a filesystem root. This shall be used for a users' private drive filesystem
	// or for a commonly shared filesystem.
	FSDrive = "nago.drive"
)

type UserRootRepository data.Repository[UserRoots, user.ID]
type UserRoots struct {
	ID    user.ID
	Roots map[string]FID
}

func (u UserRoots) Identity() user.ID {
	return u.ID
}

type NamedRootRepository data.Repository[NamedRoot, string]

type NamedRoot struct {
	ID   string
	Root FID
}

func (n NamedRoot) Identity() string {
	return n.ID
}

type OpenDriveOptions struct {
	Namespace Namespace   // Namespace defines the name space where to open or create the drive. Default is [OriginPrivate].
	Name      string      // if empty, uses [FSDrive] literal.
	User      user.ID     // If the user is set and the drive is created, it is assigned as the owner.
	Group     group.ID    // if Create is true and Group is set, this group is set as the associated group.
	Create    bool        // if true, the root is created automatically. Otherwise [os.ErrNotExists] is returned if no such root exists.
	Mode      os.FileMode // if Create use this Mode for the root element (if not 0). Only the Perm bits are used.
}

// OpenDrive either opens an existing root or creates a new one. The newly created root directory
// has an empty name and the owner is the given uid, if the permission allows it. The returned file is either
// a user-private root stored in the named per-user list or a global root stored in the global name list.
// See also [ReadDrives] to inspect the users accessible drives and [Stat] to read a file entry.
type OpenDrive func(subject auth.Subject, opts OpenDriveOptions) (Drive, error)

// Stat loads the index entry for the given file identifier to read its metadata. See also [OpenDrive]
// and [ReadDrives].
type Stat func(subject auth.Subject, fid FID) (option.Opt[File], error)

type DeleteOptions struct {
	// Recursive is only applied if the file denotes a directory.
	Recursive bool
}

// Delete removes the denoted file. It is not an error to remove a non-existing file.
type Delete func(subject auth.Subject, fid FID, opts DeleteOptions) error

type PutOptions struct {
	OriginalFilename string
	SourceHint       SourceHint
	// If KeepVersion the old file content will be kept in the files` history.
	KeepVersion bool
	Mode        os.FileMode // only the perm bits are used. If zero, the perm bits from the parent is used.
	Owner       user.ID     // only used when created, otherwise use [Chown]. If empty, the parent Owner is used.
	Group       group.ID    // only used when created, otherwise use [Chgrp]. If empty, the parent Group is used.
	Modified    time.Time   // the last change of the source, see [FileInfo].Modified. Optional.
}

// Put either creates a new file entry or re-uses an existing one and stores a new version inside the given
// parent directory.
type Put func(subject auth.Subject, parent FID, name string, src io.Reader, opts PutOptions) error

type PutFilesOptions struct {
	// PutOptions are used for each file. OriginalFilename and Modified are set automatically, and the default of the
	// SourceHint is [Upload].
	PutOptions PutOptions
	// MkDirOptions are used for each new directory.
	MkDirOptions MkDirOptions
	// Language of the errors, which the user sees, e.g. the window. The default is the one of the subject.
	Language i18n.Bundler
	// OnChange is called after a file or a directory has been entered. Files arrive at the same time, thus it is called
	// from different goroutines.
	OnChange func()
}

// PutFiles stores the files, which the user has picked or dropped, including all of their directories, inside the given
// parent directory, see [core.ImportFilesOptions.OnSelect]. It decides about each file and returns, while the
// content is still on its way: it is streamed directly from the browser into the blob store. A file is skipped, if there
// is already one with the same path, the same size and the same time of the last change. Any other existing file gets a
// new version, like with [Put]. The user sees the progress and the errors in the browser.
//
// There is no limit for the size of the tree. However, each change of a directory reads all of its entries, thus some
// 10,000 files within a single directory slow down the upload and the other changes of all drives.
type PutFiles func(subject auth.Subject, parent FID, files []core.SelectedFile, opts PutFilesOptions)

type MkDirOptions struct {
	User  user.ID     // if empty, uses the global named lookup. If the user is set, it is assigned as the owner and this denotes a private drive.
	Group group.ID    // if Create is true and Group is set, this group is set as the associated group.
	Mode  os.FileMode // if Create use this Mode for the root element (if not 0). Only the Perm bits are used.
}

// MkDir creates a new directory within the given parent, if it does not yet exist. If it already exists, it returns
// the existing directory. If a file already exists, an [os.ErrExist] is returned.
type MkDir func(subject auth.Subject, parent FID, name string, opts MkDirOptions) (File, error)

// Get opens the desired version to read which is identified by the given blob identifier.
// An empty version identifier returns the latest blob from history. The returned File may also return a
// [io.ReadSeekCloser] but that depends on the given blob store implementation.
type Get func(subject auth.Subject, fid FID, version BID) (option.Opt[core.File], error)

// Zip takes the given options and returns a zip file containing all given files in their latest version.
// The implementation may optimize and create the file on the fly, thus browsers may not be able to show
// a download progress.
type Zip func(subject auth.Subject, fids []FID) (core.File, error)

// LoadMetaInfo returns the currently available meta information. The access rights are checked against the
// given file identifier.
type LoadMetaInfo func(subject auth.Subject, fid FID, key Sha3H256) (option.Opt[MetaInfo], error)

// ScrapeMetaInfo inspects the given file and specific blob and tries to read, extract, parse and prepare
// as much as it can. This may take a lot of time, as it may involve a lot of time. Any existing [MetaInfo] is
// replaced on success.
type ScrapeMetaInfo func(ctx context.Context, subject auth.Subject, fid FID, key Sha3H256) (option.Opt[MetaInfo], error)

// OpenFS represents the underlying data using the file system contract.
type OpenFS func(subject auth.Subject, parent FID) (fs.FS, error)

// Chown changes the owner of the given file.
type Chown func(subject auth.Subject, uid user.ID, fid FID) error

// Chgrp changes the group of the given file.
type Chgrp func(subject auth.Subject, gid group.ID, fid FID) error

// Chmod sets the virtual and portable permission bits.
type Chmod func(subject auth.Subject, mode os.FileMode, fid FID) error

// Rename tries to rename the given file. It ensures that the filename is unique and valid in the parent directory,
// even though we actually would not need that limitation.
type Rename func(subject auth.Subject, fid FID, newName string) error

// Move relocates a file or directory into a new parent directory (reparent). It requires write permission on
// both the current parent and the destination directory (unix rename semantics; the moved file itself does not
// need to be writable). The file keeps its FID, its version history and its per-file ACL grants. Moving a
// directory into itself or into one of its own descendants is rejected with [os.ErrInvalid], and a name
// collision in the destination directory is rejected with [os.ErrExist].
type Move func(subject auth.Subject, fid FID, newParent FID) error

// FindDrive is the inverse of [OpenDrive] and inspects the given fid to eventually return the declaring root drive.
// The current implementation requires O(n) on all (global and private) drive namespaces, thus be careful if you
// have a lot of drives.
type FindDrive func(subject auth.Subject, fid FID) (option.Opt[Drive], error)

// A Grantee identifies the target of a per-file access grant. Exactly one of the fields must be set: either a
// concrete [user.ID] or a [group.ID]. A group grant is honored for all members of that group.
type Grantee struct {
	User  user.ID  // if set, the grant targets this single user.
	Group group.ID // if set, the grant targets this group and thereby all its members.
}

// IsZero reports whether neither a user nor a group is set.
func (g Grantee) IsZero() bool {
	return g.User == "" && g.Group == ""
}

// Valid reports whether exactly one of user or group is set.
func (g Grantee) Valid() bool {
	return (g.User == "") != (g.Group == "")
}

// UserGrantee is a small constructor for a user [Grantee].
func UserGrantee(uid user.ID) Grantee {
	return Grantee{User: uid}
}

// GroupGrantee is a small constructor for a group [Grantee].
func GroupGrantee(gid group.ID) Grantee {
	return Grantee{Group: gid}
}

// FileGrant describes which permissions a distinct [Grantee] currently holds on a file. See [ReadFileGrants].
type FileGrant struct {
	Grantee     Grantee
	Permissions []permission.ID
}

// GrantFileAccess grants the given per-file resource permissions to a user or group on a distinct file object.
// This supplements the unix owner/group/other permission bits with a flexible, additive ACL. Only a subject
// which may write the file (owner, write permission or SU) is allowed to change its ACL. Granting is additive
// and idempotent. Use the convenience sets [PermsReader] or [PermsWriter] for the common cases. See also
// [RevokeFileAccess] and [ReadFileGrants].
type GrantFileAccess func(subject auth.Subject, fid FID, grantee Grantee, perms ...permission.ID) error

// RevokeFileAccess removes the given per-file resource permissions from a user or group. Removing a permission
// which was not granted is not an error. The same authorization rules as for [GrantFileAccess] apply.
type RevokeFileAccess func(subject auth.Subject, fid FID, grantee Grantee, perms ...permission.ID) error

// ReadFileGrants returns the currently effective per-file grants (the additive ACL) for the given file.
// The subject must be allowed to read the file. Note that this does not resolve indirect grants (e.g. group
// memberships or roles); it only lists the direct grants stored on this file object.
type ReadFileGrants func(subject auth.Subject, fid FID) ([]FileGrant, error)

// Namespace describes the name space to use to lookup the root FID by name.
type Namespace int

func (n Namespace) String() string {
	switch n {
	case NamespacePrivate:
		return "private"
	case NamespaceGlobal:
		return "global"
	default:
		return fmt.Sprintf("unknown (%d)", n)
	}
}

const (
	// NamespacePrivate denotes a drive root which is originated in the private name space of a user.
	NamespacePrivate Namespace = iota

	// NamespaceGlobal denotes a drive root which is originated in the global drive name space.
	NamespaceGlobal

	// NamespaceShared denotes a drive root which is originated in the shared drive name space.
	// This is currently only reserved and not yet implemented.
	NamespaceShared
)

type Drive struct {
	Namespace Namespace // Origin of the namespace
	Name      string    // Name is unique within a distinct [Namespace] namespace
	Root      FID       // Root refers to the first root directory of the drive
}

// ReadDrives returns those file roots which are either defined as a drive root or declared by a share and are
// visible for the given user. See also [Stat] and [OpenDrive].
type ReadDrives func(subject auth.Subject, uid user.ID) iter.Seq2[Drive, error]

type WalkDir func(subject auth.Subject, root FID, walker func(fid FID, file File, err error) error) error

// UseCases represents the surface for manipulating drive objects. Each mutating use case will publish one or
// more events into the event bus. These are all concrete types of [Activity].
// To find out which drive was actually affected, inspect the Activity element and use [FindDrive].
type UseCases struct {
	OpenDrive        OpenDrive
	ReadDrives       ReadDrives
	FindDrive        FindDrive
	Stat             Stat
	MkDir            MkDir
	Delete           Delete
	WalkDir          WalkDir
	Put              Put
	PutFiles         PutFiles
	Get              Get
	Zip              Zip
	Rename           Rename
	Move             Move
	GrantFileAccess  GrantFileAccess
	RevokeFileAccess RevokeFileAccess
	ReadFileGrants   ReadFileGrants
}

func NewUseCases(bus events.Bus, repo Repository, globalRootRepo NamedRootRepository, userRootRepo UserRootRepository, fileBlobs blob.Store, rdb *rebac.DB) UseCases {
	// IMPORTANT: we must ensure that no evil locks occur. No (huge) payload use case call must be stalled or at least must stall other concurrent calls
	var mutex sync.Mutex

	walkDirFn := NewWalkDir(repo)
	dirs := newDirectories(&mutex, bus, repo, rdb)
	put := newPut(dirs, fileBlobs)

	return UseCases{
		OpenDrive:        NewOpenDrive(&mutex, repo, globalRootRepo, userRootRepo),
		Stat:             NewStat(repo),
		ReadDrives:       NewReadDrives(globalRootRepo, userRootRepo),
		FindDrive:        NewFindDrive(repo, globalRootRepo, userRootRepo),
		MkDir:            newMkDir(dirs),
		Delete:           NewDelete(&mutex, bus, repo, walkDirFn, fileBlobs, rdb),
		WalkDir:          walkDirFn,
		Put:              put,
		PutFiles:         newPutFiles(dirs, put),
		Get:              NewGet(repo, fileBlobs),
		Zip:              NewZip(repo, fileBlobs, walkDirFn),
		Rename:           NewRename(&mutex, bus, repo),
		Move:             NewMove(&mutex, bus, repo, walkDirFn),
		GrantFileAccess:  NewGrantFileAccess(&mutex, repo, rdb),
		RevokeFileAccess: NewRevokeFileAccess(&mutex, repo, rdb),
		ReadFileGrants:   NewReadFileGrants(repo, rdb),
	}
}

var validFilename = regexp.MustCompile(`^[^<>:"/\\|?*\x00-\x1F]+$`)

// ValidateName checks if the given string can be safely used as a file name on common operating systems like
// windows, macos or linux. Even though we may support arbitrary strings, the user can't when downloading
// a file or within a zip file. This also lowers the attack surface at the users side.
func ValidateName(name string) error {
	if len(name) > 255 || !validFilename.MatchString(name) {
		return fmt.Errorf("invalid file name: %q: %w", name, os.ErrInvalid)
	}

	return nil
}
