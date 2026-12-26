# Demo content modeled on the mockup

[Français](README.fr.md)

Four series, fourteen landscapes drawn by the program (no real photo), tags, print formats and the
"About" and "Contact" texts of the mockup. The content is in French.

```
pip install --require-hashes -r tools/demo-maquette/requirements.txt
python3 tools/demo-maquette/photos.py /tmp/demo     # 14 JPEGs + manifest.json
DEMO_CONTENT=true DEMO_DIR=/tmp/demo go run ./cmd/server
```

The server only fills a portfolio without any published photo. It reads each JPEG again and
re-encodes it without metadata, in the usual web sizes. `manifest.json` describes the content;
each entry of `photos` designates a file of the folder.
