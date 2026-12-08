# version — print the build version

Usage:

```sh
panepals version
panepals --version
panepals help version
```

Output:

```sh
JSON
```

Shape:

```sh
{"name":"panepals","version":"vX.Y.Z","commit":"unknown"}
```

Tagged module installs populate version from Go build info when release ldflags
are not present. Commit is populated from release ldflags or VCS build info
when available.
