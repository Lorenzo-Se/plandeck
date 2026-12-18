# The web view stays read-only

`plandeck serve` shows the roadmap but does not change it: no dragging cards between columns, no buttons for done or drop. The write commands already give agents and people one validated way to change the roadmap; buttons in the view would be a second entry point, and can come later on top of the same write layer if they are wanted. After a write command, the CLI asks a running `serve` on `127.0.0.1` to reload at once.
