package admin

import (
	"database/sql/driver"
	"time"
)

// The timestamps are pointers because the PHP edition leaves them NULL in the
// rows it seeds.

// User is an admin account in admin_users. Admin accounts are separate from
// the application's own users.
type User struct {
	ID                     int64      `json:"id"`
	Username               string     `json:"username"`
	Password               string     `json:"-"`
	Name                   string     `json:"name"`
	Avatar                 *string    `json:"avatar"`
	RememberToken          *string    `json:"-"`
	TwoFactorSecret        *string    `json:"-"`
	TwoFactorRecoveryCodes *string    `json:"-"`
	TwoFactorConfirmedAt   *time.Time `json:"two_factor_confirmed_at"`
	// ParentID is the account above this one in the user hierarchy, and nil
	// at its top.
	ParentID *int64 `json:"parent_id"`
	// InheritPermissions, InheritRows and LimitUsers are the account's own
	// switches of the hierarchy. Nil takes the panel's.
	InheritPermissions *bool      `json:"inherit_permissions"`
	InheritRows        *bool      `json:"inherit_rows"`
	LimitUsers         *bool      `json:"limit_users"`
	CreatedAt          *time.Time `json:"created_at"`
	UpdatedAt          *time.Time `json:"updated_at"`

	Roles       []Role       `json:"roles,omitzero" model:"belongs_to_many,table=admin_role_users,parent_column=user_id,related_column=role_id"`
	Permissions []Permission `json:"permissions,omitzero" model:"belongs_to_many,table=admin_user_permissions,parent_column=user_id,related_column=permission_id"`

	Parent *User `json:"parent,omitzero" model:"belongs_to"`

	// inherited are what the accounts below give this one.
	inherited inherited
}

// TableName keeps the table name the PHP edition uses.
func (User) TableName() string { return "admin_users" }

// Role groups permissions in admin_roles. The role with the slug
// "administrator" passes every User.Can check and sees every menu item.
type Role struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	// Level ranks the role in the user hierarchy. Nobody manages accounts or
	// roles above their own level.
	Level     int64      `json:"level"`
	CreatedAt *time.Time `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`

	Permissions []Permission `json:"permissions,omitzero" model:"belongs_to_many,table=admin_role_permissions,parent_column=role_id,related_column=permission_id"`
}

// TableName keeps the table name the PHP edition uses.
func (Role) TableName() string { return "admin_roles" }

// Permission allows the HTTP methods in HTTPMethod on the paths in HTTPPath,
// in admin_permissions. The formats are the PHP edition's: methods separated
// by commas, where none means all, and one path per line.
type Permission struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Slug       string     `json:"slug"`
	HTTPMethod *string    `json:"http_method" db:"http_method"`
	HTTPPath   *string    `json:"http_path" db:"http_path"`
	CreatedAt  *time.Time `json:"created_at"`
	UpdatedAt  *time.Time `json:"updated_at"`
}

// TableName keeps the table name the PHP edition uses.
func (Permission) TableName() string { return "admin_permissions" }

// Menu is one item of the sidebar menu in admin_menu.
type Menu struct {
	ID         int64   `json:"id"`
	ParentID   int64   `json:"parent_id"`
	Order      int64   `json:"order"`
	Title      string  `json:"title"`
	Icon       string  `json:"icon"`
	URI        *string `json:"uri" db:"uri"`
	Permission *string `json:"permission"`
	// Hidden takes the item, with everything below it, out of every admin's
	// sidebar. It doesn't protect the item's page.
	Hidden    Hidden     `json:"hidden" db:"is_visible"`
	CreatedAt *time.Time `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`

	Roles []Role `json:"roles,omitzero" model:"belongs_to_many,table=admin_role_menu,parent_column=menu_id,related_column=role_id"`
}

// TableName keeps the table name the PHP edition uses.
func (Menu) TableName() string { return "admin_menu" }

// Hidden is whether a menu item is hidden. The PHP edition's column says the
// opposite, is_visible, so Hidden is stored the other way around. That keeps a
// Menu that doesn't mention it visible.
type Hidden bool

// Value implements driver.Valuer.
func (h Hidden) Value() (driver.Value, error) { return !bool(h), nil }

// Scan implements sql.Scanner.
func (h *Hidden) Scan(src any) error {
	if src == nil {
		*h = false

		return nil
	}
	visible, err := driver.Bool.ConvertValue(src)
	if err != nil {
		return err
	}
	*h = Hidden(!visible.(bool))

	return nil
}
