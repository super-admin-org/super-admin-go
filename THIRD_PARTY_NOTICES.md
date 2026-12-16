# Third-party notices

This package embeds the files below. Everything else is under the [MIT license](LICENSE).

## Font Awesome Free 5

The icon fonts in `dist/` and `resources/assets/fontawesome/webfonts/` are under the SIL OFL 1.1, and the style sheets in `resources/assets/fontawesome/scss/`, which `dist/super-admin.css` includes, are under the MIT license. The license as Font Awesome ships it:

```text
Font Awesome Free License
-------------------------

Font Awesome Free is free, open source, and GPL friendly. You can use it for
commercial projects, open source projects, or really almost whatever you want.
Full Font Awesome Free license: https://fontawesome.com/license/free.

# Icons: CC BY 4.0 License (https://creativecommons.org/licenses/by/4.0/)
In the Font Awesome Free download, the CC BY 4.0 license applies to all icons
packaged as SVG and JS file types.

# Fonts: SIL OFL 1.1 License (https://scripts.sil.org/OFL)
In the Font Awesome Free download, the SIL OFL license applies to all icons
packaged as web and desktop font files.

# Code: MIT License (https://opensource.org/licenses/MIT)
In the Font Awesome Free download, the MIT license applies to all non-font and
non-icon files.

# Attribution
Attribution is required by MIT, SIL OFL, and CC BY licenses. Downloaded Font
Awesome Free files already contain embedded comments with sufficient
attribution, so you shouldn't need to do anything additional when using these
files normally.

We've kept attribution comments terse, so we ask that you do not actively work
to remove them from files, especially code. They're a great way for folks to
learn about Font Awesome.

# Brand Icons
All brand icons are trademarks of their respective owners. The use of these
trademarks does not indicate endorsement of the trademark holder by Font
Awesome, nor vice versa. **Please do not use brand logos for any purpose except
to represent the company, product, or service to which they refer.**
```

## SortableJS

`resources/assets/sortablejs/Sortable.min.js`, which `dist/super-admin-tree.js` includes, is [SortableJS](https://github.com/SortableJS/Sortable) 1.13.0, under the MIT license:

```text
MIT License

Copyright (c) 2019 All contributors to Sortable

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Tailwind CSS and @tailwindcss/forms

`dist/super-admin.css` includes the base styles of [Tailwind CSS](https://github.com/tailwindlabs/tailwindcss/blob/main/LICENSE) and [@tailwindcss/forms](https://github.com/tailwindlabs/tailwindcss-forms/blob/main/LICENSE), both under the MIT license, copyright (c) Tailwind Labs, Inc.

## Inter

The panel's styles load the [Inter](https://github.com/rsms/inter) font from Google Fonts. The package doesn't contain the font. A browser without access to Google Fonts shows the panel in a system font.
