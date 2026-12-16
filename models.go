package admin

import "time"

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
	CreatedAt              *time.Time `json:"created_at"`
	UpdatedAt              *time.Time `json:"updated_at"`

	Roles       []Role       `json:"roles,omitzero" model:"belongs_to_many,table=admin_role_users,parent_column=user_id,related_column=role_id"`
	Permissions []Permission `json:"permissions,omitzero" model:"belongs_to_many,table=admin_user_permissions,parent_column=user_id,related_column=permission_id"`
}

// TableName keeps the table name the PHP edition uses.
func (User) TableName() string { return "admin_users" }

// Role groups permissions in admin_roles. The role with the slug
// "administrator" passes every User.Can check and sees every menu item.
type Role struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Slug      string     `json:"slug"`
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
	ID         int64      `json:"id"`
	ParentID   int64      `json:"parent_id"`
	Order      int64      `json:"order"`
	Title      string     `json:"title"`
	Icon       string     `json:"icon"`
	URI        *string    `json:"uri" db:"uri"`
	Permission *string    `json:"permission"`
	CreatedAt  *time.Time `json:"created_at"`
	UpdatedAt  *time.Time `json:"updated_at"`

	Roles []Role `json:"roles,omitzero" model:"belongs_to_many,table=admin_role_menu,parent_column=menu_id,related_column=role_id"`
}

// TableName keeps the table name the PHP edition uses.
func (Menu) TableName() string { return "admin_menu" }
