# Ranger et déplacer ses photos

[English](../disks.md)

Vos photos sont sur un ou plusieurs disques. Graphorama se souvient d'où vient chaque image en ligne : vous pouvez changer de disque, tout ranger autrement, ou reconstruire la galerie.

| Commande | Ce qu'elle fait |
| --- | --- |
| `graphorama master add` | Déclare un dossier où vous gardez vos photos : un « dossier maître » |
| `graphorama sync` | Retrouve vos photos après un rangement et note leur nouvel emplacement |
| `graphorama where` | Dit où est l'original d'une photo en ligne |

Ces trois commandes ne modifient ni votre galerie ni vos photos. Avec `-n`, `sync` montre ce qu'elle ferait, sans rien enregistrer. Pour installer la commande, voir [Publier depuis votre ordinateur](cli.md#installer).

## Pour commencer

Déclarez chaque disque une seule fois, puis publiez comme d'habitude :

```sh
graphorama master add "Disque 1" /media/lou/Disque1
graphorama push /media/lou/Disque1/Alpes/export
```

Plus tard, demandez où est l'original, même si le disque est débranché :

```sh
graphorama where lac-d-annecy
```

```
“Lac d'Annecy” (lac-d-annecy), pushed on 1 January 2027 at 11:10
Original
  Disque 1: Alpes/P1010234.RW2
    here: /media/lou/Disque1/Alpes/P1010234.RW2
```

## Recettes

### Passer de deux disques à un NAS

Le dossier `A` est sur le disque 1, le dossier `B` sur le disque 2. Vous voulez les deux sur le NAS.

Copiez les photos :

```sh
cp -r /media/lou/Disque1/A /mnt/nas/
cp -r /media/lou/Disque2/B /mnt/nas/
```

Déclarez le NAS et regardez ce qui est retrouvé :

```sh
graphorama master add "NAS" /mnt/nas
graphorama sync -n
```

La fin du message compte les photos en ligne sur chaque disque :

```
Photos online on each disk:
  Disque 1: 120 photo(s), all with another copy
  Disque 2: 80 photo(s), all with another copy
  NAS: 200 photo(s), all with another copy
```

Sans avertissement, et avec `all with another copy` (toutes ont une autre copie) pour les deux disques, enregistrez :

```sh
graphorama sync
```

Oubliez ensuite les anciens disques :

```sh
graphorama master remove "Disque 1"
graphorama master remove "Disque 2"
```

#### S'il y a un conflit

Deux disques ont parfois un fichier du même nom. Si l'un a remplacé l'autre pendant la copie, `sync` vous le dit :

```
“Port de Sète” (port-de-sete)
  ⚠ conflict: NAS: A/0001.jpg is not the same file as Disque 1: A/0001.jpg
```

Copiez de nouveau le fichier perdu, sous un autre nom, puis relancez `sync` :

```sh
cp /media/lou/Disque1/A/0001.jpg /mnt/nas/A/0001-sete.jpg
graphorama sync
```

`sync` liste aussi les photos qui manquent sur le NAS. Gardez un ancien disque tant qu'il reste un avertissement, ou tant qu'il a des photos `without another copy` (sans autre copie).

Seules les photos en ligne sont vérifiées. Pour comparer tous les fichiers, utilisez votre outil de copie.

### Remplacer un disque par un plus grand

Copiez tout le disque, débranchez l'ancien, puis indiquez le nouveau chemin :

```sh
graphorama master add "Disque 1" /media/lou/GrandDisque --moved
graphorama sync
```

### Garder une copie de sauvegarde

Copiez tout le disque, puis déclarez la copie sous un autre nom. `where` donnera les deux emplacements.

```sh
graphorama master add "Sauvegarde" /media/lou/Copie --copy
graphorama sync
```

### Réorganiser ses dossiers

Déplacez ce que vous voulez, puis lancez `graphorama sync` :

```
“Lac d'Annecy” (lac-d-annecy)
  + export: Disque 1: 2026/05/Annecy/export/P1010234.jpg
  + original: Disque 1: 2026/05/Annecy/P1010234.RW2
  - export: Disque 1: Alpes/export/P1010234.jpg
  - original: Disque 1: Alpes/P1010234.RW2

1 photo(s) checked, 1 corrected
```

### Reconstruire la galerie après la perte du serveur

Chaque disque garde une copie des titres, légendes, tags et séries. Installez un nouveau serveur, branchez vos disques, puis :

```sh
graphorama push --missing -n   # montre ce qui sera publié
graphorama push --missing      # publie, après confirmation
```

Si le site a changé d'adresse, ajoutez l'ancienne : `--from https://ancienne-adresse.fr`.

Les commandes, les comptes et les réglages ne sont pas sur vos disques : ils reviennent avec la [sauvegarde du serveur](maintain.md#sauvegarder).

## Comprendre les messages

| Message | Que faire |
| --- | --- |
| `not plugged in` | Le disque est débranché. Ce n'est pas une erreur : ses emplacements sont gardés |
| `is in its place` | Tout un disque a été copié sur ce dossier et a remplacé son identifiant : lancez la commande donnée par le message |
| `conflict` | Un autre fichier a pris la place de cette photo dans la copie : voir [S'il y a un conflit](#sil-y-a-un-conflit) |
| `not found there` | La photo manque dans la copie : copiez-la, puis relancez `sync` |
| `without another copy` | L'image ou son original n'est que sur ce disque : gardez-le |
| `found nowhere` | Le fichier n'est sur aucun disque branché. Branchez les autres et relancez `sync` |
| `To send again` | Vous avez modifié une photo ou sa description. Envoyez-la avec `graphorama push --changed` |

Tous les détails sont dans le [manuel de la commande](cli.md#retrouver-où-sont-les-originaux).
