# Changelog

## 1.5.0

- **Updates from GitHub**: the app checks for new versions and updates itself in a few seconds (Settings → Updates). Never in offline mode.
- **Test bench**: give your models the same coding jobs (FPV drone sim, to-do app, Python tool, fixing bugs, adding a feature, writing tests), with automatic scoring.
- **Live thinking**: watch reasoning models think ("Thinking… 7s"), folding into "Thought for 12s".
- **Contained projects**: temp files, caches and installs stay inside the project; Python packages go into the project's own .venv. Optional "Locked" mode on Windows.
- **Undo covers everything**: whole-project snapshots, so changes made by commands are undone too.
- **Auto-check**: syntax and page checks after every change, with errors handed back to the assistant to fix.
- **Page errors** from the preview, with an "Ask the assistant to fix this" button.
- **No runaway programs**: commands and everything they start are stopped together.
- **Code map**, **delete/move tools**, **Fast memory** (flash attention + 8-bit cache), memory meter, nicer formatting (tables, highlighted code), and smarter handling of small models.
