# Demo

A small blog with the admin panel: posts with a configured list and form (tabs, a published time that shows only for published posts, tags, a color, a fieldset of meta tags, and the comments of the post), a list you can change in place (rename a post or change its status in the list, publish or comment on a post from the list or its detail page, set several posts back to drafts, edit several posts in a row, add a post from the list, export to Excel), a detail page that shows the meta tags as JSON, a hook that sets the published time, authors that you put in order by dragging their rows, categories as a tree you order by dragging, a dashboard with a callout and folding questions, a link to the docs in the top bar, an announcement form with its own user manual, a two-step invitation that adds an author, and four extensions: the log viewer, the scheduling page, the helpers (scaffold, database terminal, commands, and routes), and Config. It uses a SQLite file, so you need nothing but Go 1.27.1 or later.

Run these commands in this folder:

```bash
cp .env.example .env
go run . key:generate
go run . migrate
go run . db:seed
go run . admin:install
go run . serve
```

Open <http://localhost:8000/admin> and log in as `admin` / `admin`.
