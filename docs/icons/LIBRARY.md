# Front desk themes

Serve desk.svg from the same origin as your app. Each symbol ID is desk- followed by the filename without .svg. Set variables on any ancestor or on individual buttons.

```html
<style>
  .kiosk { --desk-ink: #142D35; --desk-accent: #008477; --desk-tint: .15; }
  .kiosk .dark { background: #122B49; color: white; --desk-ink: white; --desk-accent: #69E5D0; }
</style>
<div class="kiosk">
  <button><svg width="64" height="64" viewBox="0 0 32 32" aria-hidden="true"><use href="desk.svg#desk-sign-in" width="32" height="32"/></svg> Sign in</button>
  <button class="dark"><svg width="64" height="64" viewBox="0 0 32 32" aria-hidden="true"><use href="desk.svg#desk-sign-out" width="32" height="32"/></svg> Sign out</button>
</div>
```

Alternatively, paste an SVG from icons/ inline. The optional tint controls translucent fills on selected icons. For monochrome, use currentColor for both colors and 0 for tint.

An img cannot inherit the page's CSS variables. Open the included HTML locally and export fixed-color SVGs for img elements or design software. The surface is preview-only. All SVGs have transparent backgrounds.

## Expanded collection

The original 24 guest symbols keep their IDs. The 120 admin symbols are grouped into ten categories in manifest.json. Use desk.svg and icons/ for theming, mono-sprite.svg and mono/ for currentColor, or duotone-sprite.svg and duotone/ for the original fixed colors. Each sprite contains the full set and shares the same IDs. Load only one inline sprite per document.

Open Front-Desk-Studio.html locally. Filter by Admin only or any category, search by name or ID, and choose a preview size in pixels. Select an icon to save its SVG or export all filtered results as a ZIP. The size selector changes the preview only.

For icon-only controls give the button an accessible name. Use visible text for important actions and statuses.
