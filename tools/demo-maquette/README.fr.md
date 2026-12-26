# Contenu de démonstration calqué sur la maquette

[English](README.md)

Quatre séries, quatorze paysages dessinés par le programme (aucune vraie photo), des tags,
des formats de tirage et les textes « À propos » et « Contact » de la maquette.

```
pip install --require-hashes -r tools/demo-maquette/requirements.txt
python3 tools/demo-maquette/photos.py /tmp/demo     # 14 JPEG + manifest.json
DEMO_CONTENT=true DEMO_DIR=/tmp/demo go run ./cmd/server
```

Le serveur ne remplit qu'un portfolio sans photo publiée. Il relit chaque JPEG et le
réencode sans métadonnée, aux tailles web habituelles. `manifest.json` décrit le contenu ;
chaque entrée de `photos` désigne un fichier du dossier.
