---
title: Languages
description: Install language packs, change TTT's display language, and keep translations up to date.
---

Language packs translate TTT's menus, commands, settings, and dialogs. English is built in. To browse other translations, open **Settings → Languages**.

## Change the display language

1. Open **Settings → Languages**. You can also reach it by choosing **Download more languages…** from **Change Display Language** or **Settings → General → Display language**.
2. Find the language by its native name and choose **Download**. Approve the pack when prompted. If a download fails, an error notification appears. Choose **Download** again to make another attempt. If the plugin is already installed but its language setup failed, use **Plugins: Reload** or **Plugins: Update** after resolving the error.
3. Once the pack is installed, choose it in the **Display language** selector above the table. You can also select it from **Change Display Language**, or choose it under **Settings → General → Display language** and click **Apply**.
4. Restart TTT when prompted to apply your selection.

You can download several packs and keep using your current language. Selecting a different display language requires a restart. Restart after updating the active pack to load its new translations.

## Available languages

The registry provides the maintained packs below. **Settings → Languages** displays each native name and locale, such as **简体中文 (zh-CN)** and **繁體中文 (zh-TW)**.

| Language | Registry display name |
|----------|--------------------------------|
| Arabic | العربية Language Pack |
| Bengali | বাংলা Language Pack |
| Chinese (Simplified) | 简体中文 Language Pack |
| Chinese (Traditional) | 繁體中文 Language Pack |
| Czech | Čeština Language Pack |
| Danish | Dansk Language Pack |
| Dutch | Nederlands Language Pack |
| Finnish | Suomi Language Pack |
| French | Français Language Pack |
| German | Deutsch Language Pack |
| Greek | Ελληνικά Language Pack |
| Hebrew | עברית Language Pack |
| Hindi | हिन्दी Language Pack |
| Hungarian | Magyar Language Pack |
| Indonesian | Bahasa Indonesia Language Pack |
| Italian | Italiano Language Pack |
| Japanese | 日本語 Language Pack |
| Korean | 한국어 Language Pack |
| Norwegian Bokmål | Norsk bokmål Language Pack |
| Persian | فارسی Language Pack |
| Polish | Polski Language Pack |
| Portuguese (Brazil) | Português (Brasil) Language Pack |
| Romanian | Română Language Pack |
| Russian | Русский Language Pack |
| Spanish | Español Language Pack |
| Swedish | Svenska Language Pack |
| Thai | ไทย Language Pack |
| Turkish | Türkçe Language Pack |
| Ukrainian | Українська Language Pack |
| Vietnamese | Tiếng Việt Language Pack |

Your terminal's support for bidirectional text and character shaping affects how Arabic, Hebrew, and Persian appear.

## Updates and offline use

**Update languages on upgrade** is enabled by default. When a newer TTT release starts, it checks installed packs for compatible translations in the background. If the active language is updated, TTT asks you to restart to use the new translations.

Installed translations are cached locally and work offline. If an update cannot be downloaded, TTT keeps the cached translations. Missing or outdated messages fall back to English individually, so a recently added command or setting may appear in English until the pack is updated.

Installed packs appear as **Installed** in Settings. To update or uninstall them, use the Plugins panel or **Plugins: Update** / **Plugins: Uninstall**. To turn off automatic language updates, disable **Update languages on upgrade** in Settings. See the [display language settings](/reference/settings/#display-language) for JSON configuration.

Language packs translate TTT's interface. Copy supplied by other plugins is maintained by those plugins.

## Return to English

Choose **English** with **Change Display Language** or in Settings, then restart TTT. English is always available.

Disabling a language plugin keeps its cached language available. Uninstalling the pack removes it from the picker and selects English if it was your chosen language; restart to apply the change.

## Help improve translations

The maintained packs use machine-generated translations, and corrections from native speakers are welcome. Report unclear or incorrect wording in the [ttt-plugins issue tracker](https://github.com/eugenioenko/ttt-plugins/issues), including the language, the current text, and your suggested wording.

To contribute a correction or a new language, see the [language-pack maintenance guide](https://github.com/eugenioenko/ttt-plugins/tree/main/i18n). The [plugin authoring reference](/guides/plugin-authoring/#language-packs) documents the catalog and manifest formats.
