# Guitar Tab Trainer — Guida a Build, Pacchetti Portatili e Release

Questa guida raccoglie tutti i comandi locali per sviluppo, test, generazione dei pacchetti portatili (singoli o completi) e pubblicazione automatica tramite GitHub Actions.

---

## 1. Sviluppo locale e test

### Avvio server di sviluppo (hot-reload)
```sh
pnpm dev
```
Compila i pacchetti condivisi e avvia l'app su `http://127.0.0.1:4200`.

### Verifiche automatiche
```sh
pnpm test                      # confini architetturali + test Vitest (Node)
pnpm typecheck                 # controllo tipi TypeScript + Angular
go test -C launcher -v ./...   # test unitari del micro-server Go
```

---

## 2. Build parziali (durante lo sviluppo)

### Solo pacchetti TypeScript condivisi
Compila `core`, `audio-engine`, `study-project` e `alphatab-adapter`:
```sh
pnpm build:packages
```

### Solo bundle web di produzione (senza launcher Go)
Genera i file statici in `apps/web/dist/web/browser`:
```sh
pnpm build
```

Per provarlo subito in locale:
```sh
python3 -m http.server 4173 --bind 127.0.0.1 --directory apps/web/dist/web/browser
```

---

## 3. Build dei pacchetti portatili e `--target`

Lo script `scripts/build-launcher.mjs` (`pnpm build:launcher`) compila il bundle web con la versione richiesta, genera lo `.zip` statico e cross-compila i binari Go portatili in `dist/release/` (cartella ignorata da git), insieme a `SHA256SUMS.txt`.

### Opzioni disponibili
- `--version <ver>`: versione mostrata nell'header dell'app (`v<ver>`) e nel launcher Go (default: `0.1.0-dev` o variabile d'ambiente `GTT_VERSION`).
- `--target <lista>`: target da generare, separati da virgola. Valori ammessi:
  - `all` *(default)* — tutti gli artefatti (`web`, `windows`, `linux`, `macos`)
  - `web` — solo `guitar-tab-trainer-web.zip`
  - `windows` — solo `guitar-tab-trainer-windows-amd64.exe`
  - `linux` — solo `guitar-tab-trainer-linux-amd64`
  - `macos` — `guitar-tab-trainer-macos-arm64` + `guitar-tab-trainer-macos-amd64`
- `--skip-web-build`: salta la ricompilazione Angular e riutilizza la build già presente in `apps/web/dist/web/browser` (utile se hai già compilato il web e vuoi rigenerare al volo solo un eseguibile Go).
- `--base-href <path>`: imposta `--base-href` di Angular (non necessario su un VirtualHost dedicato alla root `/`, utile solo per deploy in sottocartella come `/gtt/`).

### Esempi pratici
```sh
# Solo eseguibile Windows
pnpm build:launcher -- --target windows --version 0.1.0

# Solo eseguibile Linux
pnpm build:launcher -- --target linux --version 0.1.0

# Windows + Linux (senza macOS)
pnpm build:launcher -- --target windows,linux --version 0.1.0

# Solo archivio .zip del bundle web (es. per caricarlo sul VPS)
pnpm build:launcher -- --target web --version 0.1.0

# Rigenera velocemente solo il binario Linux riusando il bundle web già compilato
pnpm build:launcher -- --target linux --skip-web-build --version 0.1.0

# Release completa (Windows + Linux + macOS + web.zip + SHA256SUMS.txt)
pnpm build:launcher -- --version 0.1.0
```

### Opzioni runtime del launcher Go
Una volta compilato (es. `guitar-tab-trainer-windows-amd64.exe` o `guitar-tab-trainer-linux-amd64`):
- Doppio clic (o avvio senza argomenti): ascolta su `http://127.0.0.1:47173` e apre il browser predefinito.
- `--port <N>`: cambia porta locale (es. `--port 47174`).
- `--no-open`: avvia il server senza aprire automaticamente il browser.
- `--version`: stampa la versione ed esce.

---

## 4. Deploy su VPS con VirtualHost dedicato

Con un VirtualHost dedicato (es. `https://gtt.nospace.net/`):
1. Genera il bundle web:
   ```sh
   pnpm build:launcher -- --target web --version 0.1.0
   ```
2. Scompatta `dist/release/guitar-tab-trainer-web.zip` nella document root del VirtualHost (oppure carica direttamente `apps/web/dist/web/browser`).
3. Sul web server (Apache/Nginx):
   - Abilita **HTTPS** (necessario per `AudioWorklet` e accesso microfono).
   - Disabilita il directory listing (`Options -Indexes` / `autoindex off`).
   - Imposta il fallback SPA verso `/index.html` per le route non-file.
   - Aggiungi gli header consigliati:
     - `X-Content-Type-Options: nosniff`
     - `X-Frame-Options: DENY`
     - `Referrer-Policy: no-referrer`
     - `Permissions-Policy: camera=(), geolocation=(), microphone=(self)`

---

## 5. CI/CD su GitHub Actions

- **`.github/workflows/ci.yml`**: parte automaticamente a ogni `push` su `main` e Pull Request; esegue `pnpm test`, `pnpm typecheck`, `pnpm build` e `go test -C launcher -v ./...`.
- **`.github/workflows/release.yml`**:
  - **Pubblicazione release automatica**: crea un tag `v*` e fai push:
    ```sh
    git tag v0.1.0
    git push origin v0.1.0
    ```
    GitHub Actions compila tutti gli artefatti (`windows`, `linux`, `macos`, `web.zip`, `SHA256SUMS.txt`) e li pubblica nella pagina **Releases** del repository.
  - **Test manuale senza creare una Release**: dalla tab **Actions → Release → Run workflow** su GitHub puoi lanciare una build di prova e scaricare gli artefatti direttamente dalla run.
