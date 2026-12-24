package admin

import (
	"context"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/web"
)

// fileLinkLifetime is how long a link to a file on a private disk works.
const fileLinkLifetime = 30 * time.Minute

// isLink reports whether a stored value is already a URL rather than a path on
// a disk. The panel never deletes the file behind a URL.
func isLink(stored string) bool {
	return strings.HasPrefix(stored, "/") || strings.HasPrefix(stored, "http://") || strings.HasPrefix(stored, "https://")
}

// fileURL returns the URL of a stored file, or "" when the disk gives none. A
// private disk gives one that works for a short time.
func fileURL(ctx context.Context, disk, stored string) string {
	if stored == "" || isLink(stored) {
		return stored
	}
	link, err := storage.Use(disk).URL(ctx, stored)
	if err != nil {
		link, err = storage.Use(disk).TemporaryURL(ctx, stored, fileLinkLifetime)
	}
	if err != nil {
		return ""
	}

	return link
}

// shownFile is a stored file in a form.
type shownFile struct {
	// Path is the stored value.
	Path string
	Name string
	// URL is empty when the disk gives none.
	URL string
}

func showFile(ctx context.Context, disk, stored string) *shownFile {
	if stored == "" {
		return nil
	}

	return &shownFile{Path: stored, Name: path.Base(stored), URL: fileURL(ctx, disk, stored)}
}

// fileChange is what a request does to the file of one column.
type fileChange struct {
	disk      string
	directory string
	// old is the column's value before the request.
	old    string
	upload *web.Upload
	remove bool
	// stored is the new file's path, once store has run.
	stored string
}

// changed reports whether the column gets another value, which is then stored.
func (c *fileChange) changed() bool { return c.upload != nil || c.remove && c.old != "" }

func (c *fileChange) store(ctx context.Context) (err error) {
	if c.upload != nil {
		c.stored, err = c.upload.Store(ctx, storage.Use(c.disk), c.directory)
	}

	return err
}

// undo deletes the new file, for when the row wasn't saved. The request may
// have been canceled by then.
func (c *fileChange) undo(ctx context.Context) { discardFile(ctx, c.disk, c.stored) }

// filesChange is what a request does to the files of a list column.
type filesChange struct {
	disk      string
	directory string
	// kept are the stored files that stay, and removed those that go.
	kept    []string
	removed []string
	uploads []*web.Upload
	// stored are the new files' paths, once store has run.
	stored []string
}

func (c *filesChange) changed() bool { return len(c.uploads) > 0 || len(c.removed) > 0 }

func (c *filesChange) store(ctx context.Context) error {
	for _, upload := range c.uploads {
		stored, err := upload.Store(ctx, storage.Use(c.disk), c.directory)
		if err != nil {
			return err
		}
		c.stored = append(c.stored, stored)
	}

	return nil
}

// paths returns the column's new value: the kept files, then the new ones.
func (c *filesChange) paths() []string { return append(slices.Clone(c.kept), c.stored...) }

func (c *filesChange) undo(ctx context.Context) {
	for _, stored := range c.stored {
		discardFile(ctx, c.disk, stored)
	}
}

// removeFile deletes a file that the column f of a row of T named. A file in a
// list belongs to its row alone, as its name is random.
func removeFile[T any](ctx context.Context, disk string, f field, stored string) {
	if f.Kind == listKind {
		deleteFile(ctx, disk, stored)
		return
	}
	removeUnused[T](ctx, disk, f.Column, stored)
}

// removeUnused deletes a file that a row of T named in the column, unless
// another row still does. Call it after the row is saved or deleted.
func removeUnused[T any](ctx context.Context, disk, column, stored string) {
	if stored == "" || isLink(stored) {
		return
	}
	used, err := model.Query[T]().WhereEq(column, stored).Exists(ctx)
	if err != nil {
		slog.WarnContext(ctx, "super admin: a file wasn't deleted", "path", stored, "error", err)
		return
	}
	if !used {
		deleteFile(ctx, disk, stored)
	}
}

// deleteFile deletes a file that a row had. With the change history, it goes to
// the trash.
func deleteFile(ctx context.Context, disk, stored string) {
	if stored != "" && !isLink(stored) && !trashFile(ctx, disk, stored) {
		discardFile(ctx, disk, stored)
	}
}

// discardFile deletes a file for good. A failure only leaves a file behind, so
// it is logged and the request goes on.
func discardFile(ctx context.Context, disk, stored string) {
	if stored == "" || isLink(stored) {
		return
	}
	if err := storage.Use(disk).Delete(context.WithoutCancel(ctx), stored); err != nil {
		slog.WarnContext(ctx, "super admin: a file wasn't deleted", "path", stored, "error", err)
	}
}
