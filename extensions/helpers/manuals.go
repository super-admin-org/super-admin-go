package helpers

import admin "github.com/super-admin-org/super-admin-go"

// manuals are the user manuals of the helpers' pages.
var manuals = map[string]admin.Manual{
	"helpers/scaffold": {
		Title:   "Scaffold",
		English: "The scaffold writes a model, a migration and a resource for a new table. Use it on a developer's computer only: it writes files in the application.",
		Bangla:  "স্ক্যাফোল্ড নতুন টেবিলের জন্য মডেল, মাইগ্রেশন ও রিসোর্স লিখে দেয়। শুধু ডেভেলপারের কম্পিউটারে ব্যবহার করুন: এটি অ্যাপ্লিকেশনে ফাইল লেখে।",
		Steps: []admin.ManualStep{
			{Target: "[data-grid-create]", English: "Press New to describe a table.", Bangla: "নতুন টেবিল বর্ণনা করতে New চাপুন।"},
			{Target: `[data-manual="row-actions"]`, English: "Open a saved scaffold to see its code, or edit it to write its files again.", Bangla: "সংরক্ষিত স্ক্যাফোল্ড খুলে কোড দেখুন, বা এডিট করে ফাইলগুলো আবার লিখুন।"},
		},
		Docs: "helpers-scaffold",
	},
	"helpers/scaffold/form": {
		Title:   "Scaffold: form",
		English: "Describe the table. Saving writes the files that you tick.",
		Bangla:  "টেবিলটি বর্ণনা করুন। সেভ করলে যে ফাইলগুলো টিক দেবেন সেগুলো লেখা হবে।",
		Steps: []admin.ManualStep{
			{Target: "#table_name", English: "Type the table's name, such as blog_posts.", Bangla: "টেবিলের নাম লিখুন, যেমন blog_posts।"},
			{Target: "#model_name", English: "Type the model's name, such as BlogPost, or leave it empty.", Bangla: "মডেলের নাম লিখুন, যেমন BlogPost, বা খালি রাখুন।"},
			{Target: "#writes", English: "Tick what saving writes: the model, the migration, the resource, and the menu item.", Bangla: "সেভ করলে কী লেখা হবে টিক দিন: মডেল, মাইগ্রেশন, রিসোর্স ও মেনু আইটেম।"},
			{Target: "#columns-label", English: "Add the columns: a name and a type each, and the input of the form.", Bangla: "কলাম যোগ করুন: প্রতিটির নাম, টাইপ ও ফর্মের ইনপুট।"},
			{Target: `[data-manual="save"]`, English: "Press Save to write the files.", Bangla: "ফাইলগুলো লিখতে Save চাপুন।"},
			{English: "Run the command migrate on the page Commands, then restart the application to see the new page.", Bangla: "Commands পেজে migrate কমান্ড চালান, তারপর নতুন পেজ দেখতে অ্যাপ্লিকেশন রিস্টার্ট করুন।"},
		},
		Docs: "helpers-scaffold",
	},
	"helpers/terminal/database": {
		Title:   "Database terminal",
		English: "Run SQL on a database connection and see the rows. A change can't be undone, so read with select first.",
		Bangla:  "ডাটাবেস কানেকশনে SQL চালান এবং সারিগুলো দেখুন। পরিবর্তন ফেরানো যায় না, তাই আগে select দিয়ে পড়ুন।",
		Steps: []admin.ManualStep{
			{Target: "#connection", English: "Choose the connection.", Bangla: "কানেকশন বেছে নিন।"},
			{Target: "#query", English: "Type the SQL, such as select * from admin_users.", Bangla: "SQL লিখুন, যেমন select * from admin_users।"},
			{Target: `[data-manual="run"]`, English: "Press Run.", Bangla: "Run চাপুন।"},
			{Target: "[data-sql-result]", English: "Read the rows, or the number of rows changed.", Bangla: "সারিগুলো, বা কতগুলো সারি বদলেছে তা দেখুন।"},
		},
		Docs: "helpers-database",
	},
	"helpers/terminal/commands": {
		Title:   "Commands",
		English: "Run a command of the application, such as migrate, and read what it prints.",
		Bangla:  "অ্যাপ্লিকেশনের একটি কমান্ড চালান, যেমন migrate, এবং এর আউটপুট পড়ুন।",
		Steps: []admin.ManualStep{
			{Target: `[data-manual="commands"]`, English: "Press a command in the list to put it in the box.", Bangla: "তালিকার কোনো কমান্ড চাপলে সেটি বক্সে বসে যায়।"},
			{Target: "#command", English: "Type or change the command and its options.", Bangla: "কমান্ড ও এর অপশন লিখুন বা বদলান।"},
			{Target: `[data-manual="run"]`, English: "Press Run.", Bangla: "Run চাপুন।"},
			{Target: "[data-command-output]", English: "Read what the command printed.", Bangla: "কমান্ড যা প্রিন্ট করেছে তা পড়ুন।"},
		},
		Docs: "helpers-commands",
	},
	"helpers/routes": {
		Title:   "Routes",
		English: "Every route of the application: its methods, URI, name, handler and middleware.",
		Bangla:  "অ্যাপ্লিকেশনের সব রাউট: মেথড, URI, নাম, হ্যান্ডলার ও মিডলওয়্যার।",
		Steps: []admin.ManualStep{
			{Target: `[data-manual="filter"]`, English: "Filter by method, URI, name or handler.", Bangla: "মেথড, URI, নাম বা হ্যান্ডলার দিয়ে ছাঁকুন।"},
			{Target: `[data-manual="routes"]`, English: "Press a column title to sort the routes.", Bangla: "রাউট সাজাতে কলামের শিরোনাম চাপুন।"},
		},
		Docs: "helpers-routes",
	},
}
