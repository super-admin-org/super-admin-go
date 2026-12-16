# Demo

A small blog with the admin panel: posts with a configured list and form, authors with the default pages, a dashboard, and both extensions. It uses a SQLite file, so you need nothing but Go 1.27.1 or later.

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
