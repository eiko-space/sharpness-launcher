# Sharpness Launcher

Ein Launcher für Minecraft Java 26.4.1 im Sharpness-Look: Texture Packs, Flügel, Capes, Skins und Mods an einem Ort.

![Vorschau](Vorschau.jpg)

## Installieren

1. [Sharpness-Setup.msi herunterladen](https://github.com/eiko-space/sharpness-launcher/releases/latest/download/Sharpness-Setup.msi) und doppelklicken. Admin-Rechte sind nicht nötig.
2. Windows kann warnen, weil die Datei nicht signiert ist.
3. Launcher starten, anmelden, einrichten, spielen.

Neue Versionen holt sich der Launcher selbst. Du brauchst ein gekauftes Minecraft.

„Spielen“ startet Minecraft auf Wunsch direkt über [Prism Launcher](https://prismlauncher.org) (GPL-3.0). Den lädt Sharpness unverändert von dessen offizieller Seite, angemeldet wird im Fenster von Prism. Prism gehört nicht zu Sharpness. Alternativ geht der offizielle Minecraft Launcher.

## Selber bauen

`packen.sh ORDNER` baut Programm und Installer (Go, go-winres, wixl, Python mit Pillow). Tests: `go test .` und `node uitest.mjs 1`.

## Rechte

Texturen, Flügel, Capes und Code gehören zum Sharpness-Projekt, alle Rechte vorbehalten. Schriften und Bibliotheken von anderen stehen in `ui/lizenzen.txt`.

Kein offizielles Minecraft-Produkt. Nicht von Mojang oder Microsoft genehmigt oder mit ihnen verbunden.
