# App Space

Self-hosted Docker App Store for **UGOS Pro**, featuring curated community catalogs, custom repository support, Compose/CLI import, and a visual 6-step container installer.

## Custom Catalogs

App Space supports loading external app catalogs via **Repositories / Settings** using a raw JSON URL (such as [`space-catalog`](../space-catalog)).

## Development

### Frontend
```sh
cd frontend
npm install
npm run dev
```

### Backend
```sh
cd backend
go run .
```

### Build UGOS Pro `.upk` Package
```sh
./build.sh
```
