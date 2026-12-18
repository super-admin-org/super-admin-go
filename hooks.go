package admin

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// refusal is an error of a hook that the admin may read.
type refusal struct{ message string }

func (r *refusal) Error() string { return r.message }

// Refuse returns an error for a hook that stops a save or a delete, with a
// message that the page shows to the admin:
//
//	res.Deleting(func(ctx context.Context, post *models.Post) error {
//		if post.Published {
//			return admin.Refuse("Unpublish the post before you delete it.")
//		}
//		return nil
//	})
//
// Any other error of a hook fails the request, and the admin sees only that
// something went wrong.
func Refuse(message string) error { return &refusal{message} }

// Saving runs a hook before a form saves a row, after the form's values are
// set on it. creating is whether the row is new. The hook may change the
// fields that the form writes. It runs in the save's transaction: queries with
// ctx are part of it, and an error saves nothing.
func (res *ResourceOf[T]) Saving(hook func(ctx context.Context, item *T, creating bool) error) *ResourceOf[T] {
	res.saving = append(res.saving, hook)

	return res
}

// Saved runs a hook after a form saved a row and its links, in the same
// transaction as Saving: an error still saves nothing. A new row has its ID.
func (res *ResourceOf[T]) Saved(hook func(ctx context.Context, item *T, creating bool) error) *ResourceOf[T] {
	res.saved = append(res.saved, hook)

	return res
}

// Deleting runs a hook before a row is deleted, by its delete button or with
// selected rows. It runs in the delete's transaction, and an error deletes
// nothing.
func (res *ResourceOf[T]) Deleting(hook func(ctx context.Context, item *T) error) *ResourceOf[T] {
	res.deleting = append(res.deleting, hook)

	return res
}

// Deleted runs a hook after a row is deleted, in the same transaction as
// Deleting: an error deletes nothing. The panel deletes the row's files once
// the transaction is done.
func (res *ResourceOf[T]) Deleted(hook func(ctx context.Context, item *T) error) *ResourceOf[T] {
	res.deleted = append(res.deleted, hook)

	return res
}

// remove deletes rows with the hooks, in one transaction.
func (res *ResourceOf[T]) remove(ctx context.Context, items []T) (removed []T, err error) {
	err = db.Transaction(ctx, func(ctx context.Context) error {
		// A tree deletes the rows below too, before their parents.
		if items, err = res.withBelow(ctx, items); err != nil {
			return err
		}
		removed = items
		for i := range items {
			for _, hook := range res.deleting {
				if err := hook(ctx, &items[i]); err != nil {
					return err
				}
			}
			if err := model.Delete(ctx, &items[i]); err != nil {
				return err
			}
			for _, hook := range res.deleted {
				if err := hook(ctx, &items[i]); err != nil {
					return err
				}
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return removed, nil
}
