# CI и проверки релизов

[Оглавление](README.md) | [English](../en/ci.md)

## Проверки в текущем репозитории

Файлов GitHub Actions в `.github/workflows/` нет. Для проверки используйте команды ниже в чистой копии репозитория. Требуются Go 1.26.9 или новее, Node.js с npm и Python 3. Для сборки релиза нужны Bash и `sha256sum` либо `shasum`.

Запускайте команды из корня. `GOWORK=off` исключает влияние родительского рабочего пространства Go. Если локальный каталог `release/` содержит резервные копии с файлами Go, команды с `./...` могут захватить их. Для полной проверки используйте чистую копию, сохранив данные рабочей установки.

```bash
npm --prefix html ci
npm --prefix html run build
GOWORK=off go mod verify
GOWORK=off go vet ./...
GOWORK=off go test ./...
GOWORK=off go build -trimpath -o Cavitate .
python3 scripts/check-doc-links.py
python3 -m unittest discover -s scripts -p 'test_*.py'
bash -n build-release.sh
bash -n scripts/release-checksums.sh
```

## Проверка шести бинарников

```bash
out="$(mktemp -d)"
RELEASE_DIR="$out" ./build-release.sh all
python3 scripts/check-release-artifacts.py "$out"
```

Проверяются имена, состав каталога, SHA-256, формат и архитектура файлов. Запуск на каждой ОС проверяйте отдельно. [Проверка сборки](release-verification.md).
