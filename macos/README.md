# Яндекс Почта в T3 Code на macOS

Нужны Go 1.23.4 или новее и инструменты командной строки Xcode. В настройках почтового ящика включите [доступ по IMAP](https://yandex.ru/support/yandex-360/customers/mail/ru/mail-clients/others.html). Затем создайте в Яндекс ID пароль приложения типа «Почта».

Из корня репозитория выполните:

```sh
install_dir="$HOME/Library/Application Support/mcp-email"
install -d -m 700 "$install_dir"
go build -o "$install_dir/mcp-email-server" ./cmd/server
swiftc macos/store-mail-password.swift -o "$install_dir/store-mail-password"
install -m 700 macos/run-yandex-mcp "$install_dir/run-yandex-mcp"
install -m 700 macos/run-yandex-multi "$install_dir/run-yandex-multi"
```

Для нового ящика укажите его адрес и введите пароль приложения в терминале macOS. Ввод скрыт. Пароль хранится в Связке ключей macOS.

```sh
account="your-address@yandex.ru"
read -rs app_password
printf '%s' "$app_password" | "$install_dir/store-mail-password" store "$account"
unset app_password
```

В настройках MCP в T3 Code добавьте один сервер с командой `/Users/USERNAME/Library/Application Support/mcp-email/run-yandex-multi`. Передайте адреса ящиков отдельными аргументами. Адрес используется как `account_name`. Чтобы задать короткое имя, передайте аргумент в формате `имя=адрес`, используя латинские буквы и цифры в имени. Письма каждого аккаунта индексируются отдельно в общей базе SQLite. Запустите новую сессию T3 Code для загрузки инструментов.

Поиск проверяет выбранные папки по IMAP. При первом обращении он индексирует до 100 последних писем в каждой папке. В дальнейшем загружает новые сообщения по UID. Кэш находится в каталоге установки. Для запуска с одним ящиком и отдельной базой также доступен `run-yandex-mcp`.

Инструмент `trash_email` принимает адресуемые поля из `search_emails` и перемещает одно письмо в папку, помеченную сервером как корзина. Чтобы искать в ней, укажите папку `Trash` явно.
