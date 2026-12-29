package appconfig

import admin "github.com/super-admin-org/super-admin-go"

// manuals are the user manuals of the page and its form.
var manuals = map[string]admin.Manual{
	"config": {
		Title:   "Config",
		English: "Settings of the application, kept in the database. The application's code reads each one by its name.",
		Bangla:  "অ্যাপ্লিকেশনের সেটিংস, যা ডাটাবেসে রাখা হয়। অ্যাপ্লিকেশনের কোড প্রতিটি সেটিং তার নাম দিয়ে পড়ে।",
		Steps: []admin.ManualStep{
			{Target: "[data-grid-create]", English: "Press New to add a setting.", Bangla: "নতুন সেটিং যোগ করতে New চাপুন।"},
			{Target: "[data-cell-copy]", English: "Press the button beside a name to copy the code that reads the setting.", Bangla: "সেটিংটি পড়ার কোড কপি করতে নামের পাশের বাটনটি চাপুন।"},
			{Target: `[data-sa-target="#grid-filter"]`, English: "Open Filter to find a setting by its name or value.", Bangla: "নাম বা মান দিয়ে সেটিং খুঁজতে Filter খুলুন।"},
			{Target: `[data-manual="row-actions"]`, English: "Use the buttons of a row to view, edit or delete the setting.", Bangla: "কোনো সেটিং দেখতে, এডিট করতে বা মুছতে সেই সারির বাটনগুলো ব্যবহার করুন।"},
		},
		Docs: "config",
	},
	"config/form": {
		Title:   "Config: form",
		English: "Add a setting, or change one.",
		Bangla:  "নতুন সেটিং যোগ করুন, বা কোনোটি বদলান।",
		Steps: []admin.ManualStep{
			{Target: `[name="name"]`, English: "Type the name that the code reads, with dots for groups, such as site.title.", Bangla: "কোড যে নাম পড়ে সেটি লিখুন, দল বোঝাতে ডট দিন, যেমন site.title।"},
			{Target: `[name="value"]`, English: "Type the value.", Bangla: "মান লিখুন।"},
			{Target: `[name="description"]`, English: "Write what the setting is for, so that others understand it.", Bangla: "সেটিংটি কী কাজে লাগে লিখুন, যাতে অন্যরা বুঝতে পারেন।"},
			{Target: `[data-manual="save"]`, English: "Press Save. The value works at once.", Bangla: "Save চাপুন। মানটি সাথে সাথে কাজ করবে।"},
		},
		Docs: "config",
	},
}
