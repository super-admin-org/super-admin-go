package admin_test

import (
	"context"
	"net/url"
	"slices"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	admin "github.com/super-admin-org/super-admin-go"
)

// Order has its lines in another table, its prices in a list of objects, and
// its address in one object.
type Order struct {
	ID        int64
	Number    string
	Prices    db.JSON[[]Price]
	Address   db.JSON[Address]
	CreatedAt time.Time
	UpdatedAt time.Time

	Lines []OrderLine `model:"has_many"`
}

type OrderLine struct {
	ID        int64
	OrderID   int64
	Product   string
	Quantity  int64
	Gift      bool
	Size      string
	Shipped   *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Price struct {
	Label  string
	Amount float64
}

type Address struct {
	Street string
	City   string
	// Note isn't on the form, so an edit keeps it.
	Note string
}

func createOrdersTables(ctx context.Context) error {
	if err := schema.Create(ctx, "orders", func(table *schema.Blueprint) {
		table.ID()
		table.String("number")
		table.JSON("prices")
		table.JSON("address")
		table.Timestamps()
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "order_lines", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("order_id").Constrained().CascadeOnDelete()
		table.String("product")
		table.Integer("quantity")
		table.Boolean("gift")
		table.String("size")
		table.Timestamp("shipped").Nullable()
		table.Timestamps()
	})
}

func orderForm(f *admin.Form[Order]) {
	f.Text("Number")
	admin.HasMany(f, "Lines", func(f *admin.Form[OrderLine]) {
		f.Text("Product")
		f.Number("Quantity").Range(1, 99)
		f.Switch("Gift")
		f.Select("Size").Options(admin.Choice("s", "Small"), admin.Choice("l", "Large")).Default("l")
	})
	admin.Rows(f, "Prices", func(f *admin.Form[Price]) {
		f.Text("Label")
		f.Number("Amount")
	})
	admin.Embeds(f, "Address", func(f *admin.Form[Address]) {
		f.Text("Street")
		f.Text("City").Optional()
	})
}

type orders struct{ *laraveltest.Client }

func openOrders(t *testing.T) orders {
	t.Helper()

	return openOrdersWith(t, admin.NewResource[Order]("orders", "Orders").Form(orderForm))
}

func openOrdersWith(t *testing.T, res *admin.ResourceOf[Order]) orders {
	t.Helper()

	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New(res)}})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	return orders{client}
}

func (o orders) form(changes url.Values) url.Values {
	form := url.Values{
		"number":           {"A-1"},
		"lines[_key][]":    {"", ""},
		"lines[product][]": {"Pen", "Ink"}, "lines[quantity][]": {"2", "1"},
		"lines[gift][]": {"0", "1"}, "lines[size][]": {"s", "l"},
		"prices[label][]": {"Net", "Gross"}, "prices[amount][]": {"10", "11.9"},
		"address[street]": {"1 Main Street"}, "address[city]": {""},
	}
	for name, values := range changes {
		if values == nil {
			delete(form, name)
		} else {
			form[name] = values
		}
	}

	return form
}

func (o orders) order(t *testing.T) Order {
	t.Helper()

	order, err := model.Query[Order]().With("lines").OrderBy("id").First(o.Context())
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(order.Lines, func(a, b OrderLine) int { return int(a.ID - b.ID) })

	return order
}

func TestNestedFormsShowTheirInputs(t *testing.T) {
	o := openOrders(t)

	o.Get("/admin/orders/create").AssertOK().
		AssertSeeHTML(`<th scope="col" class="px-2 py-2">Product <span class="text-red-500">*</span></th>`).
		AssertSeeHTML(`<th scope="col" class="px-2 py-2">Gift</th>`).
		AssertSeeHTML(`<template data-list-template>`).
		AssertSeeHTML(`<input type="hidden" name="lines[_key][]" value="">`).
		AssertSeeHTML(`name="lines[quantity][]" value="" aria-label="Quantity"`).
		AssertSeeHTML(`<option value="l" selected>Large</option>`).
		AssertSeeHTML(`<input type="hidden" name="lines[gift][]" value="0">`).
		AssertSeeHTML(`name="prices[amount][]" value="" aria-label="Amount"`).
		AssertSeeHTML(`id="address[street]" name="address[street]" value=""`).
		AssertDontSeeHTML(`name="prices[_key][]"`)
}

func TestNestedFormsAreSaved(t *testing.T) {
	o := openOrders(t)

	o.From("/admin/orders/create").Post("/admin/orders", o.form(nil)).AssertRedirect("/admin/orders")
	order := o.order(t)
	if len(order.Lines) != 2 || order.Lines[0].Product != "Pen" || order.Lines[0].Quantity != 2 || order.Lines[0].Gift || order.Lines[0].Size != "s" ||
		order.Lines[1].Product != "Ink" || !order.Lines[1].Gift || order.Lines[1].OrderID != order.ID {
		t.Errorf("lines = %+v", order.Lines)
	}
	if !slices.Equal(order.Prices.V, []Price{{"Net", 10}, {"Gross", 11.9}}) {
		t.Errorf("prices = %+v", order.Prices.V)
	}
	if order.Address.V != (Address{Street: "1 Main Street"}) {
		t.Errorf("address = %+v", order.Address.V)
	}

	// The edit page shows the rows with their IDs.
	page := "/admin/orders/" + id(order.ID)
	pen, ink := order.Lines[0], order.Lines[1]
	o.Get(page + "/edit").AssertOK().
		AssertSeeHTML(`<input type="hidden" name="lines[_key][]" value="` + id(pen.ID) + `">`).
		AssertSeeHTML(`name="lines[product][]" value="Ink"`).
		AssertSeeHTML(`<input type="hidden" name="lines[gift][]" value="1">`).
		AssertSeeHTML(`name="prices[amount][]" value="11.9"`).
		AssertSeeHTML(`name="address[street]" value="1 Main Street"`)

	// An edit changes a row, removes the one it leaves out, and adds one.
	if err := model.Update(o.Context(), &order, db.Values{"address": db.JSON[Address]{V: Address{Street: "1 Main Street", Note: "Ring twice"}}}); err != nil {
		t.Fatal(err)
	}
	o.From(page+"/edit").Put(page, o.form(url.Values{
		"lines[_key][]": {id(pen.ID), ""}, "lines[product][]": {"Pencil", "Paper"}, "lines[quantity][]": {"3", "9"},
		"lines[gift][]": {"1", "0"}, "lines[size][]": {"l", "s"},
		"prices[label][]": {"Total"}, "prices[amount][]": {"5"},
		"address[street]": {"2 Side Street"}, "address[city]": {"Dhaka"},
	})).AssertRedirect("/admin/orders")

	order = o.order(t)
	if len(order.Lines) != 2 || order.Lines[0].ID != pen.ID || order.Lines[0].Product != "Pencil" || order.Lines[0].Quantity != 3 || !order.Lines[0].Gift ||
		order.Lines[1].Product != "Paper" || order.Lines[1].ID == ink.ID {
		t.Errorf("lines after an edit = %+v", order.Lines)
	}
	o.AssertDatabaseMissing("order_lines", map[string]any{"id": ink.ID})
	if !slices.Equal(order.Prices.V, []Price{{"Total", 5}}) {
		t.Errorf("prices after an edit = %+v", order.Prices.V)
	}
	if order.Address.V != (Address{Street: "2 Side Street", City: "Dhaka", Note: "Ring twice"}) {
		t.Errorf("address after an edit = %+v", order.Address.V)
	}

	// Without rows, the lines are deleted.
	o.From(page+"/edit").Put(page, o.form(url.Values{
		"lines[_key][]": nil, "lines[product][]": nil, "lines[quantity][]": nil, "lines[gift][]": nil, "lines[size][]": nil,
	})).AssertRedirect("/admin/orders")
	o.AssertDatabaseCount("order_lines", 0)
}

func TestNestedFormsRefuseWrongRows(t *testing.T) {
	o := openOrders(t)

	for _, c := range []struct {
		field  string
		values url.Values
	}{
		{"lines.product.1", url.Values{"lines[product][]": {"Pen", ""}}},
		{"lines.quantity.0", url.Values{"lines[quantity][]": {"two", "1"}}},
		{"lines.quantity.1", url.Values{"lines[quantity][]": {"2", "100"}}},
		{"lines.size.0", url.Values{"lines[size][]": {"xl", "l"}}},
		{"lines.product", url.Values{"lines[product][]": {"Pen"}}},
		{"prices.amount.0", url.Values{"prices[amount][]": {"", "1"}}},
		{"address.street", url.Values{"address[street]": {""}}},
	} {
		o.From("/admin/orders/create").Post("/admin/orders", o.form(c.values)).AssertRedirectBackWithErrors(c.field)
	}
	o.AssertDatabaseCount("orders", 0)
	o.AssertDatabaseCount("order_lines", 0)

	// The page shows the rows as they were sent, with the error at its input.
	o.From("/admin/orders/create").Post("/admin/orders", o.form(url.Values{"lines[product][]": {"Pen", ""}})).
		AssertSee("The product field is required.").
		AssertSeeHTML(`name="lines[product][]" value="Pen"`).
		AssertSeeHTML(`name="lines[quantity][]" value="1"`).
		AssertSeeHTML(`<input type="hidden" name="lines[gift][]" value="1">`).
		AssertSeeHTML(`<input type="hidden" name="lines[_key][]" value="">`).
		AssertDontSee("nil").
		AssertSeeHTML(`name="address[street]" value="1 Main Street"`)

	// So the rows can be sent again.
	o.From("/admin/orders/create").Post("/admin/orders", o.form(nil)).AssertRedirect("/admin/orders")
}

func TestARowThatWasDeletedMeanwhileStopsTheSave(t *testing.T) {
	o := openOrders(t)
	o.From("/admin/orders/create").Post("/admin/orders", o.form(nil)).AssertRedirect("/admin/orders")
	order := o.order(t)
	page := "/admin/orders/" + id(order.ID)

	o.From(page+"/edit").Put(page, o.form(url.Values{"number": {"B-2"}, "lines[_key][]": {"999999", ""}})).
		AssertRedirectBackWithErrors("_form").AssertSee("was deleted meanwhile")
	if got := o.order(t); got.Number != "A-1" || len(got.Lines) != 2 {
		t.Errorf("order = %+v", got)
	}
}
