package admin

// The manuals of the panel's own pages, and the generic manuals of the pages
// of a resource. A step's target is a hook of the page's view: an id, or a
// data attribute such as data-manual="save".

var (
	stepNew = ManualStep{
		Target:  "[data-grid-create]",
		English: "Press New to add a row.",
		Bangla:  "নতুন সারি যোগ করতে New চাপুন।",
	}
	stepSearch = ManualStep{
		Target:  "[data-grid-search]",
		English: "Type in the search box and press Enter to find rows.",
		Bangla:  "সার্চ বক্সে লিখে Enter চাপুন, মিলে যাওয়া সারিগুলো দেখাবে।",
	}
	stepFilter = ManualStep{
		Target:  `[data-sa-target="#grid-filter"]`,
		English: "Open Filter to narrow the rows by their columns.",
		Bangla:  "কলাম দিয়ে সারি ছেঁকে নিতে Filter খুলুন।",
	}
	stepRow = ManualStep{
		Target:  `[data-manual="row-actions"]`,
		English: "Use the buttons of a row to view, edit or delete it.",
		Bangla:  "কোনো সারি দেখতে, এডিট করতে বা মুছতে সেই সারির বাটনগুলো ব্যবহার করুন।",
	}
	stepSelect = ManualStep{
		Target:  "[data-grid-select-all]",
		English: "Tick rows, then choose above the list what to do with all of them, such as Delete.",
		Bangla:  "সারিগুলো টিক দিন, তারপর তালিকার উপরে সবগুলোর জন্য কাজ বেছে নিন, যেমন Delete।",
	}
	stepExport = ManualStep{
		Target:  `[data-manual="export"]`,
		English: "Press Export to download the rows as a file.",
		Bangla:  "সারিগুলো ফাইল হিসেবে ডাউনলোড করতে Export চাপুন।",
	}
	stepColumns = ManualStep{
		Target:  `[data-manual="columns"]`,
		English: "Press Columns to show or hide columns.",
		Bangla:  "কলাম দেখাতে বা লুকাতে Columns চাপুন।",
	}
	stepDrag = ManualStep{
		Target:  "[data-grid-drag]",
		English: "Drag a row by its handle to change the order, then press Save order.",
		Bangla:  "হ্যান্ডেল ধরে সারি টেনে ক্রম বদলান, তারপর Save order চাপুন।",
	}
	stepPages = ManualStep{
		Target:  `[data-manual="pagination"]`,
		English: "Move between the pages of the list at its bottom.",
		Bangla:  "তালিকার নিচে এক পেজ থেকে আরেক পেজে যান।",
	}
	stepFields = ManualStep{
		Target:  `[data-manual="fields"]`,
		English: "Fill in the fields. Those marked * are required. A red message under a field says what to fix.",
		Bangla:  "ঘরগুলো পূরণ করুন। * চিহ্নিত ঘর পূরণ করা বাধ্যতামূলক। কোনো ঘরের নিচে লাল লেখা থাকলে সেটি ঠিক করুন।",
	}
	stepAfter = ManualStep{
		Target:  `[data-manual="after-save"]`,
		English: "Choose the page that opens after saving: the list, the row, this form again, or a new form.",
		Bangla:  "সেভের পরে কোন পেজ খুলবে বেছে নিন: তালিকা, সারিটি, আবার এই ফর্ম, বা নতুন ফর্ম।",
	}
	stepSave = ManualStep{
		Target:  `[data-manual="save"]`,
		English: "Press Save.",
		Bangla:  "Save চাপুন।",
	}

	needRoles = ManualNeed{
		Page:    "auth/roles",
		English: "A user gets their pages through roles, so create the roles first.",
		Bangla:  "ইউজার রোলের মাধ্যমে পেজ খোলার অনুমতি পান, তাই আগে রোল তৈরি করুন।",
	}
	needPermissions = ManualNeed{
		Page:    "auth/permissions",
		English: "A role is a set of permissions, so create the permissions first.",
		Bangla:  "রোল হলো পারমিশনের সেট, তাই আগে পারমিশন তৈরি করুন।",
	}
)

// listManual is the manual of a resource's list.
func listManual(title string) Manual {
	return Manual{
		Title:   title + ": list",
		English: "This list shows the rows of " + title + ". Find a row, open it, or change many rows at once.",
		Bangla:  "এই তালিকায় " + title + "-এর সারিগুলো দেখা যায়। সারি খুঁজুন, খুলুন, বা একসাথে অনেক সারি বদলান।",
		Steps:   []ManualStep{stepNew, stepSearch, stepFilter, stepRow, stepSelect, stepExport, stepColumns, stepDrag, stepPages},
		Docs:    "lists",
	}
}

// formManual is the manual of a resource's create and edit pages.
func formManual(title string) Manual {
	return Manual{
		Title:   title + ": form",
		English: "Add a row to " + title + ", or change one.",
		Bangla:  title + "-এ নতুন সারি যোগ করুন, বা কোনো সারি বদলান।",
		Steps:   []ManualStep{stepFields, stepAfter, stepSave},
		Docs:    "forms",
	}
}

// showManual is the manual of a resource's detail page.
func showManual(title string) Manual {
	return Manual{
		Title:   title + ": detail",
		English: "This page shows one row of " + title + " in full.",
		Bangla:  "এই পেজে " + title + "-এর একটি সারির সব তথ্য দেখা যায়।",
		Steps: []ManualStep{
			{Target: `[data-manual="edit"]`, English: "Press Edit to change the row.", Bangla: "সারিটি বদলাতে Edit চাপুন।"},
			{Target: `[data-manual="delete"]`, English: "Press Delete to remove the row.", Bangla: "সারিটি মুছতে Delete চাপুন।"},
			{Target: `[data-manual="list"]`, English: "Press List to go back to all the rows.", Bangla: "সব সারিতে ফিরতে List চাপুন।"},
		},
		Docs: "details",
	}
}

// treeManual is the manual of a resource's list shown as a tree.
func treeManual(title string) Manual {
	return Manual{
		Title:   title + ": tree",
		English: "The rows of " + title + " are shown as a tree. Drag them to change their order and their parent.",
		Bangla:  title + "-এর সারিগুলো গাছের মতো দেখানো হয়। টেনে এনে ক্রম ও প্যারেন্ট বদলান।",
		Steps: []ManualStep{
			{Target: "[data-menu-tree]", English: "Drag a row up, down, or onto another row to put it inside.", Bangla: "সারিকে উপরে, নিচে বা অন্য সারির ভেতরে টেনে আনুন।"},
			{Target: "[data-menu-expand]", English: "Press Expand or Collapse to open or close every branch.", Bangla: "সব শাখা খুলতে বা বন্ধ করতে Expand বা Collapse চাপুন।"},
			{Target: "[data-menu-save]", English: "Press Save to keep the new order.", Bangla: "নতুন ক্রম রাখতে Save চাপুন।"},
		},
		Docs: "tree",
	}
}

// builtInManuals are the manuals of the panel's own pages. extensions is
// whether the page Extensions is there.
func builtInManuals(extensions bool) []pageManual {
	manuals := []pageManual{
		{page: "auth/login", manual: Manual{
			Title:   "Login",
			English: "Log in with the account an administrator gave you. A developer makes the first account with the command admin:create-user.",
			Bangla:  "প্রশাসকের দেওয়া অ্যাকাউন্ট দিয়ে লগইন করুন। প্রথম অ্যাকাউন্টটি ডেভেলপার admin:create-user কমান্ড দিয়ে তৈরি করেন।",
			Steps: []ManualStep{
				{Target: "#username", English: "Type your username.", Bangla: "আপনার ইউজারনেম লিখুন।"},
				{Target: "#password", English: "Type your password.", Bangla: "আপনার পাসওয়ার্ড লিখুন।"},
				{Target: "#remember", English: "Tick Remember me to stay logged in on this computer.", Bangla: "এই কম্পিউটারে লগইন থাকতে Remember me টিক দিন।"},
				{Target: `[data-manual="login"]`, English: "Press Login. When your account uses two-factor login, the next page asks for a code.", Bangla: "Login চাপুন। অ্যাকাউন্টে টু-ফ্যাক্টর লগইন চালু থাকলে পরের পেজে একটি কোড চাইবে।"},
			},
			Docs: "login",
		}},
		{page: "auth/two-factor/challenge", manual: Manual{
			Title:   "Two-factor code",
			English: "Your account uses two-factor login: prove that it is you with a code.",
			Bangla:  "আপনার অ্যাকাউন্টে টু-ফ্যাক্টর লগইন চালু: কোড দিয়ে প্রমাণ করুন যে এটি আপনি।",
			Steps: []ManualStep{
				{Target: "#code", English: "Open your authenticator app and type the 6-digit code it shows.", Bangla: "অথেন্টিকেটর অ্যাপ খুলে সেখানে দেখানো ৬ সংখ্যার কোডটি লিখুন।"},
				{Target: `[data-manual="verify"]`, English: "Press Verify.", Bangla: "Verify চাপুন।"},
				{Target: `[data-manual="recovery"]`, English: "Lost your phone? Open Use a recovery code and type one of the codes you saved.", Bangla: "ফোন হারিয়েছেন? Use a recovery code খুলে সংরক্ষিত একটি রিকভারি কোড লিখুন।"},
			},
			Docs: "login",
		}},
		{page: "dashboard", manual: Manual{
			Title:   "Dashboard",
			English: "The dashboard is the first page after login.",
			Bangla:  "লগইনের পরে প্রথম পেজ হলো ড্যাশবোর্ড।",
			Steps: []ManualStep{
				{Target: `[data-manual="cards"]`, English: "Each card counts the rows of a resource. Press a card to open its list.", Bangla: "প্রতিটি কার্ড একটি রিসোর্সের সারি গোনে। কার্ড চাপলে তার তালিকা খোলে।"},
				{Target: "#sidebar", English: "Open the pages you may use from the menu on the left.", Bangla: "বাঁয়ের মেনু থেকে আপনার অনুমতি থাকা পেজগুলো খুলুন।"},
				{Target: "#user-menu", English: "Your name, at the top right, opens your settings, two-factor login and Log out.", Bangla: "উপরে ডানে আপনার নাম চাপলে নিজের সেটিংস, টু-ফ্যাক্টর লগইন ও লগআউট পাবেন।"},
			},
			Docs: "dashboard",
		}},
		{page: "auth/setting", manual: Manual{
			Title:   "User setting",
			English: "Change your own name, picture and password.",
			Bangla:  "নিজের নাম, ছবি ও পাসওয়ার্ড বদলান।",
			Steps: []ManualStep{
				{Target: "#name", English: "Change your name.", Bangla: "নাম বদলান।"},
				{Target: "#avatar", English: "Choose a picture for your account.", Bangla: "অ্যাকাউন্টের জন্য একটি ছবি বেছে নিন।"},
				{Target: "#current_password", English: "To change your password, type the current one, then the new one twice. Leave them empty to keep it.", Bangla: "পাসওয়ার্ড বদলাতে বর্তমানটি, তারপর নতুনটি দুবার লিখুন। আগেরটি রাখতে ঘরগুলো খালি রাখুন।"},
				stepSave,
			},
			Docs: "account",
		}},
		{page: "auth/two-factor", manual: Manual{
			Title:   "Two-factor login",
			English: "Protect your account with a code from an authenticator app, such as Google Authenticator or Microsoft Authenticator.",
			Bangla:  "Google Authenticator বা Microsoft Authenticator-এর মতো অ্যাপের কোড দিয়ে অ্যাকাউন্ট সুরক্ষিত করুন।",
			Steps: []ManualStep{
				{Target: `[data-manual="turn-on"]`, English: "Press Turn on two-factor.", Bangla: "Turn on two-factor চাপুন।"},
				{Target: `[data-manual="qr"]`, English: "Scan the QR code with your authenticator app.", Bangla: "অথেন্টিকেটর অ্যাপ দিয়ে QR কোডটি স্ক্যান করুন।"},
				{Target: "#code", English: "Type the code that the app shows, then press Confirm and turn on.", Bangla: "অ্যাপে দেখানো কোড লিখে Confirm and turn on চাপুন।"},
				{Target: `[data-manual="recovery-codes"]`, English: "Save the recovery codes somewhere safe. Each one logs you in once without your phone.", Bangla: "রিকভারি কোডগুলো নিরাপদ জায়গায় রাখুন। প্রতিটি কোড দিয়ে ফোন ছাড়া একবার লগইন করা যায়।"},
				{Target: "#disable-password", English: "To turn it off, type your password and press Turn off two-factor.", Bangla: "বন্ধ করতে পাসওয়ার্ড লিখে Turn off two-factor চাপুন।"},
			},
			Needs: []ManualNeed{{
				Page:    "auth/panel",
				English: "The Panel settings choose whether two-factor login is off, optional or required.",
				Bangla:  "টু-ফ্যাক্টর লগইন বন্ধ, ঐচ্ছিক না বাধ্যতামূলক, তা প্যানেল সেটিংস ঠিক করে।",
			}},
			Docs: "two-factor",
		}},
		{page: "auth/users", manual: Manual{
			Title:   "Users",
			English: "Users are the accounts that may log in to the panel. Their roles decide which pages they may open.",
			Bangla:  "ইউজার হলো সেই অ্যাকাউন্টগুলো যারা প্যানেলে লগইন করতে পারে। তাদের রোল ঠিক করে তারা কোন পেজ খুলতে পারবে।",
			Steps: []ManualStep{
				{Target: "[data-grid-create]", English: "Press New to add an account.", Bangla: "নতুন অ্যাকাউন্ট যোগ করতে New চাপুন।"},
				stepSearch,
				{Target: `[data-manual="row-actions"]`, English: "Edit a user to change their roles or password. Delete removes the account.", Bangla: "রোল বা পাসওয়ার্ড বদলাতে ইউজার এডিট করুন। Delete অ্যাকাউন্টটি মুছে দেয়।"},
				{Target: `[data-manual="hierarchy"]`, English: "Administrators: open Hierarchy settings to turn on the user tree, where a user also has the permissions and rows of the users below.", Bangla: "প্রশাসকরা: ইউজার ট্রি চালু করতে Hierarchy settings খুলুন। এতে একজন ইউজার তার নিচের ইউজারদের পারমিশন ও সারিও পান।"},
			},
			Needs: []ManualNeed{needRoles, needPermissions},
			Docs:  "users",
		}},
		{page: "auth/users/form", manual: Manual{
			Title:   "Users: form",
			English: "Create an account, or change one.",
			Bangla:  "অ্যাকাউন্ট তৈরি করুন, বা কোনো অ্যাকাউন্ট বদলান।",
			Steps: []ManualStep{
				{Target: "#username", English: "Type the username that the person logs in with.", Bangla: "যে ইউজারনেম দিয়ে ব্যক্তি লগইন করবেন সেটি লিখুন।"},
				{Target: "#name", English: "Type the person's name.", Bangla: "ব্যক্তির নাম লিখুন।"},
				{Target: "#password", English: "Type a password twice. When you edit, leave it empty to keep the old one.", Bangla: "পাসওয়ার্ড দুবার লিখুন। এডিট করার সময় আগেরটি রাখতে ঘর খালি রাখুন।"},
				{Target: "#roles", English: "Tick the roles. The user may open what the roles' permissions allow.", Bangla: "রোল টিক দিন। রোলের পারমিশন যা অনুমতি দেয়, ইউজার তা-ই খুলতে পারবেন।"},
				{Target: "#permissions", English: "Tick permissions for this user alone, besides the roles' ones.", Bangla: "রোলের পারমিশনের বাইরে শুধু এই ইউজারের জন্য পারমিশন টিক দিন।"},
				{Target: "#parent_id", English: "Choose the user above this one. Permissions and rows flow up to the parent, never down.", Bangla: "এই ইউজারের উপরের ইউজার বেছে নিন। পারমিশন ও সারি উপরে প্যারেন্টের কাছে যায়, কখনো নিচে নয়।"},
				stepSave,
			},
			Needs: []ManualNeed{needRoles, needPermissions},
			Docs:  "users",
		}},
		{page: "auth/roles", manual: Manual{
			Title:   "Roles",
			English: "A role is a named set of permissions, such as Editor. Give roles to users.",
			Bangla:  "রোল হলো পারমিশনের একটি নামযুক্ত সেট, যেমন Editor। ইউজারদের রোল দিন।",
			Steps: []ManualStep{
				{Target: "[data-grid-create]", English: "Press New to add a role.", Bangla: "নতুন রোল যোগ করতে New চাপুন।"},
				stepSearch,
				{Target: `[data-manual="row-actions"]`, English: "Edit a role to change its permissions. Every user with the role gets the change.", Bangla: "পারমিশন বদলাতে রোল এডিট করুন। এই রোলের সব ইউজার পরিবর্তনটি পাবেন।"},
			},
			Needs: []ManualNeed{needPermissions},
			Docs:  "roles",
		}},
		{page: "auth/roles/form", manual: Manual{
			Title:   "Roles: form",
			English: "Name the role and tick the permissions it gives.",
			Bangla:  "রোলের নাম দিন এবং এটি যে পারমিশনগুলো দেবে সেগুলো টিক দিন।",
			Steps: []ManualStep{
				{Target: "#slug", English: "Type a short slug, such as editor.", Bangla: "একটি ছোট স্লাগ লিখুন, যেমন editor।"},
				{Target: "#name", English: "Type the name that admins see, such as Editor.", Bangla: "অ্যাডমিনরা যে নাম দেখবেন সেটি লিখুন, যেমন Editor।"},
				{Target: "#level", English: "Type the role's level. A higher number ranks higher: nobody changes users and roles above their own level.", Bangla: "রোলের লেভেল লিখুন। বড় সংখ্যা মানে উঁচু পদ: নিজের লেভেলের উপরের ইউজার ও রোল কেউ বদলাতে পারে না।"},
				{Target: "#permissions", English: "Tick the permissions that the role gives.", Bangla: "রোলটি যে পারমিশনগুলো দেবে সেগুলো টিক দিন।"},
				stepSave,
			},
			Needs: []ManualNeed{needPermissions},
			Docs:  "roles",
		}},
		{page: "auth/permissions", manual: Manual{
			Title:   "Permissions",
			English: "A permission allows some HTTP methods on some paths of the panel, such as GET on /posts*. Roles and users get permissions.",
			Bangla:  "পারমিশন প্যানেলের কিছু পাথে কিছু HTTP মেথড ব্যবহারের অনুমতি দেয়, যেমন /posts*-এ GET। রোল ও ইউজার পারমিশন পায়।",
			Steps: []ManualStep{
				{Target: "[data-grid-create]", English: "Press New to add a permission.", Bangla: "নতুন পারমিশন যোগ করতে New চাপুন।"},
				stepSearch,
				stepRow,
			},
			Docs: "permissions",
		}},
		{page: "auth/permissions/form", manual: Manual{
			Title:   "Permissions: form",
			English: "Say which pages the permission opens.",
			Bangla:  "পারমিশনটি কোন পেজগুলো খোলার অনুমতি দেয় তা লিখুন।",
			Steps: []ManualStep{
				{Target: "#slug", English: "Type a short slug, such as posts.edit.", Bangla: "একটি ছোট স্লাগ লিখুন, যেমন posts.edit।"},
				{Target: "#name", English: "Type the name that admins see, such as Edit posts.", Bangla: "অ্যাডমিনরা যে নাম দেখবেন সেটি লিখুন, যেমন Edit posts।"},
				{Target: "#http_method", English: "Tick the methods it allows. None ticked allows every method.", Bangla: "যে মেথডগুলো অনুমতি পাবে টিক দিন। কিছু টিক না দিলে সব মেথড অনুমতি পায়।"},
				{Target: "#http_path", English: "Type one path per line, without the panel's prefix, such as /posts*. The * stands for any text.", Bangla: "প্রতি লাইনে একটি পাথ লিখুন, প্যানেলের প্রিফিক্স ছাড়া, যেমন /posts*। * যেকোনো লেখার জায়গা নেয়।"},
				stepSave,
			},
			Docs: "permissions",
		}},
		{page: "auth/menu", manual: Manual{
			Title:   "Menu",
			English: "The menu is the sidebar on the left. Add items, put items inside others, and choose who sees them.",
			Bangla:  "মেনু হলো বাঁয়ের সাইডবার। আইটেম যোগ করুন, এক আইটেমের ভেতরে আরেকটি রাখুন, এবং কে দেখবে তা বেছে নিন।",
			Steps: []ManualStep{
				{Target: `[data-manual="menu-form"]`, English: "Fill in the form: the parent, the title, the icon and the URI, such as posts. Then press Submit.", Bangla: "ফর্মটি পূরণ করুন: প্যারেন্ট, টাইটেল, আইকন ও URI, যেমন posts। তারপর Submit চাপুন।"},
				{Target: ".dd-switch", English: "Switch an item off to hide it, and everything inside it, from the menu of every admin. Switch it on to show it again. This is saved at once.", Bangla: "কোনো আইটেমের সুইচ বন্ধ করলে সেটি ও তার ভেতরের সবকিছু সব অ্যাডমিনের মেনু থেকে লুকিয়ে যায়। আবার দেখাতে সুইচ চালু করুন। এটি সাথে সাথে সেভ হয়।"},
				{Target: "[data-menu-tree]", English: "Drag the items to change their order, or onto another item to put them inside it.", Bangla: "আইটেম টেনে ক্রম বদলান, বা অন্য আইটেমের উপর টেনে তার ভেতরে রাখুন।"},
				{Target: "[data-menu-save]", English: "Press Save to keep the new order.", Bangla: "নতুন ক্রম রাখতে Save চাপুন।"},
				{Target: "[data-menu-expand]", English: "Press Expand or Collapse to open or close every branch.", Bangla: "সব শাখা খুলতে বা বন্ধ করতে Expand বা Collapse চাপুন।"},
			},
			Needs: []ManualNeed{
				{Page: "auth/roles", English: "An item can show to some roles only.", Bangla: "কোনো আইটেম শুধু কিছু রোলকে দেখানো যায়।"},
				{Page: "auth/permissions", English: "An item can need a permission. Admins without it don't see the item.", Bangla: "আইটেমের জন্য পারমিশন লাগতে পারে। যাদের পারমিশন নেই তারা আইটেমটি দেখবেন না।"},
			},
			Docs: "menu",
		}},
		{page: "auth/menu/form", manual: Manual{
			Title:   "Menu: form",
			English: "Change a menu item.",
			Bangla:  "একটি মেনু আইটেম বদলান।",
			Steps: []ManualStep{
				{Target: "#parent_id", English: "Choose the item that it is inside, or ROOT for the top.", Bangla: "কোন আইটেমের ভেতরে থাকবে বেছে নিন, বা উপরের স্তরের জন্য ROOT।"},
				{Target: "#title", English: "Type the title shown in the menu.", Bangla: "মেনুতে যে টাইটেল দেখাবে সেটি লিখুন।"},
				{Target: "#icon", English: "Choose an icon.", Bangla: "একটি আইকন বেছে নিন।"},
				{Target: "#uri", English: "Type the page's path in the panel, such as posts, or a full URL.", Bangla: "প্যানেলে পেজের পাথ লিখুন, যেমন posts, বা পূর্ণ URL।"},
				{Target: "#roles", English: "Tick the roles that see the item. None ticked shows it to everyone.", Bangla: "যে রোলগুলো আইটেমটি দেখবে টিক দিন। কিছু টিক না দিলে সবাই দেখবে।"},
				stepSave,
			},
			Needs: []ManualNeed{
				{Page: "auth/roles", English: "An item can show to some roles only.", Bangla: "কোনো আইটেম শুধু কিছু রোলকে দেখানো যায়।"},
			},
			Docs: "menu",
		}},
		{page: "auth/logs", manual: Manual{
			Title:   "Operation log",
			English: "The operation log lists what admins did in the panel: who, on which page, when, and from where.",
			Bangla:  "অপারেশন লগে প্যানেলে অ্যাডমিনদের কাজের তালিকা থাকে: কে, কোন পেজে, কখন ও কোথা থেকে।",
			Steps: []ManualStep{
				stepFilter,
				{Target: `[data-manual="row-actions"]`, English: "Open an entry to see what was sent. Passwords are never kept.", Bangla: "কী পাঠানো হয়েছিল দেখতে একটি এন্ট্রি খুলুন। পাসওয়ার্ড কখনো রাখা হয় না।"},
				{Target: "[data-grid-select-all]", English: "Tick old entries and delete them together.", Bangla: "পুরনো এন্ট্রিগুলো টিক দিয়ে একসাথে মুছুন।"},
				stepPages,
			},
			Needs: []ManualNeed{{
				Page:    "auth/panel",
				English: "The Panel settings choose what the log keeps: everything, only the changes, or nothing.",
				Bangla:  "লগে কী থাকবে—সবকিছু, শুধু পরিবর্তন, না কিছুই না—তা প্যানেল সেটিংস ঠিক করে।",
			}},
			Docs: "operation-log",
		}},
		{page: "auth/logs/show", manual: showManual("Operation log")},
		{page: "auth/history", manual: Manual{
			Title:   "Change history",
			English: "The change history keeps the old and new values of everything admins change in the panel. Only administrators open it.",
			Bangla:  "প্যানেলে অ্যাডমিনরা যা বদলান, তার আগের ও পরের মান চেঞ্জ হিস্ট্রিতে থাকে। শুধু প্রশাসকরা এটি খুলতে পারেন।",
			Steps: []ManualStep{
				{Target: `[data-sa-target="#grid-filter"]`, English: "Open Filter to find a change by the admin, the kind of change, the model, the record ID or the time.", Bangla: "কে বদলেছেন, কী ধরনের পরিবর্তন, কোন মডেল, রেকর্ড আইডি বা সময় দিয়ে খুঁজতে Filter খুলুন।"},
				{Target: `[data-manual="row-actions"]`, English: "Press View to see the values before and after the change, and to roll it back.", Bangla: "পরিবর্তনের আগের ও পরের মান দেখতে এবং পরিবর্তনটি ফিরিয়ে নিতে View চাপুন।"},
				stepPages,
			},
			Docs: "change-history",
		}},
		{page: "auth/history/show", manual: Manual{
			Title:   "Change history: detail",
			English: "This page shows one change, field by field. You can put the old values back.",
			Bangla:  "এই পেজে একটি পরিবর্তন ঘর ধরে ধরে দেখা যায়। আপনি আগের মান ফিরিয়ে আনতে পারেন।",
			Steps: []ManualStep{
				{Target: `[data-manual="values"]`, English: "Compare the values before and after. A secret, such as a password, is never kept.", Bangla: "আগের ও পরের মান মিলিয়ে দেখুন। পাসওয়ার্ডের মতো গোপন তথ্য কখনো রাখা হয় না।"},
				{Target: `[data-manual="rollback"]`, English: "Press Roll back this change to put these old values back. When something changed again later, the page asks first.", Bangla: "এই আগের মানগুলো ফিরিয়ে আনতে Roll back this change চাপুন। পরে আবার কিছু বদলে থাকলে পেজটি আগে জিজ্ঞেস করবে।"},
				{Target: `[data-manual="rollback-all"]`, English: "Press Roll back the whole request to undo everything that was saved together, such as a deleted user with its roles.", Bangla: "একসাথে সেভ হওয়া সবকিছু ফিরিয়ে নিতে Roll back the whole request চাপুন, যেমন মুছে ফেলা ইউজার ও তার রোল।"},
			},
			Docs: "change-history",
		}},
		{page: "auth/templates", manual: Manual{
			Title:   "Templates",
			English: "A template is the look of the whole panel. Every admin sees the template you activate.",
			Bangla:  "টেমপ্লেট হলো পুরো প্যানেলের চেহারা। আপনি যে টেমপ্লেট চালু করবেন, সব অ্যাডমিন সেটিই দেখবেন।",
			Steps: []ManualStep{
				{Target: `[data-manual="templates"]`, English: "Look at the preview of each template.", Bangla: "প্রতিটি টেমপ্লেটের প্রিভিউ দেখুন।"},
				{Target: `[data-manual="activate"]`, English: "Press Activate on the template you want.", Bangla: "যে টেমপ্লেট চান তার Activate চাপুন।"},
				{Target: `[data-manual="reset"]`, English: "Press Use the default to go back to the application's template.", Bangla: "অ্যাপ্লিকেশনের ডিফল্ট টেমপ্লেটে ফিরতে Use the default চাপুন।"},
			},
			Docs: "templates",
		}},
		{page: "auth/panel", manual: Manual{
			Title:   "Panel settings",
			English: "Settings for the whole panel and every admin.",
			Bangla:  "পুরো প্যানেল ও সব অ্যাডমিনের জন্য সেটিংস।",
			Steps: []ManualStep{
				{Target: "#title", English: "Change the panel's name.", Bangla: "প্যানেলের নাম বদলান।"},
				{Target: "#two_factor", English: "Choose whether admins need two-factor login.", Bangla: "অ্যাডমিনদের টু-ফ্যাক্টর লগইন লাগবে কিনা বেছে নিন।"},
				{Target: "#operation_log", English: "Choose what the operation log keeps.", Bangla: "অপারেশন লগ কী রাখবে বেছে নিন।"},
				{Target: "#manual", English: "Show or hide these user manuals.", Bangla: "এই ইউজার ম্যানুয়ালগুলো দেখান বা লুকান।"},
				{Target: "#manual_language", English: "Choose the language of the manuals: English, Bangla, or both.", Bangla: "ম্যানুয়ালের ভাষা বেছে নিন: ইংরেজি, বাংলা, বা দুটোই।"},
				{Target: "#manual_super_admin", English: "Show or hide the manuals of the panel's own pages.", Bangla: "প্যানেলের নিজস্ব পেজগুলোর ম্যানুয়াল দেখান বা লুকান।"},
				{Target: "#manual_project", English: "Show or hide the manuals of the application's pages.", Bangla: "অ্যাপ্লিকেশনের পেজগুলোর ম্যানুয়াল দেখান বা লুকান।"},
				{Target: "#manual_hidden", English: "Tick the pages that show no manual.", Bangla: "যে পেজগুলোতে ম্যানুয়াল দেখাবে না সেগুলো টিক দিন।"},
				stepSave,
			},
			Docs: "panel-settings",
		}},
	}
	if extensions {
		manuals = append(manuals, pageManual{page: "auth/extensions", manual: Manual{
			Title:   "Extensions",
			English: "Extensions add pages to the panel. A developer installs them in the application; here you add their menu items and permissions.",
			Bangla:  "এক্সটেনশন প্যানেলে নতুন পেজ যোগ করে। ডেভেলপার এগুলো অ্যাপ্লিকেশনে ইনস্টল করেন; এখানে আপনি এদের মেনু আইটেম ও পারমিশন যোগ করেন।",
			Steps: []ManualStep{
				{Target: `[data-manual="import"]`, English: "Press Import to add the extension's menu items and permissions.", Bangla: "এক্সটেনশনের মেনু আইটেম ও পারমিশন যোগ করতে Import চাপুন।"},
				{English: "Give the extension's permission to the roles that use it, on the page Roles.", Bangla: "Roles পেজে যে রোলগুলো এক্সটেনশনটি ব্যবহার করবে তাদের এর পারমিশন দিন।"},
				{Target: `[data-manual="open"]`, English: "Press Open to use the extension.", Bangla: "এক্সটেনশনটি ব্যবহার করতে Open চাপুন।"},
			},
			Docs: "extensions",
		}})
	}

	return manuals
}
