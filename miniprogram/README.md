# WeKnora Mini Program

This directory contains a lightweight WeChat Mini Program client for WeKnora.

Current first-phase capabilities:

- account login with email/password and JWT refresh;
- API Key mode for internal debugging;
- list and select knowledge bases;
- import a web URL into a knowledge base;
- streaming knowledge-base chat;
- retry failed answers;
- session history and message loading;
- delete sessions;
- Chinese/English UI.

## Getting started

1. Open `miniprogram/` in WeChat DevTools.
2. Copy `project.private.config.json.example` to `project.private.config.json` and set your real Mini Program AppID.
3. For local development, open **Settings** and fill in the WeKnora HTTPS API URL.
4. Sign in with an WeKnora account, or use a tenant API Key for internal debugging.
5. Open **Knowledge**, select a knowledge base, import a URL, or switch to **Chat**.

## Production configuration

Before release, set the public HTTPS API domain in `utils/config.js`:

```js
const PRODUCTION_BASE_URL = "https://your-weknora.example.com";
```

When this value is non-empty, the API URL field in Settings is locked and the Mini Program always uses the production domain.

The WeKnora backend must be reachable over HTTPS on port 443, and the domain must be added to the Mini Program `request` legal domain list in the WeChat MP admin console.

## Authentication

The production flow uses the existing WeKnora authentication API:

- `POST /api/v1/auth/login`
- `POST /api/v1/auth/refresh`

The access token is stored in `weknora_auth` and sent as:

```http
Authorization: Bearer <token>
```

API Key mode remains available for internal testing and sends:

```http
X-API-Key: <api-key>
```

For public multi-user release, do not distribute a long-lived tenant API Key. The recommended production architecture is a WeChat login/BFF gateway that exchanges `wx.login()` code for an `openid`, maps it to an WeKnora user, and issues a short-lived JWT.

## Chat and history

- Chat requests use `wx.request` with chunked reception and incrementally parse SSE events.
- Session history is available from the chat header.
- Message history is loaded through `GET /api/v1/messages/{sessionId}/load`.
- Session deletion uses `DELETE /api/v1/sessions/{sessionId}`.

## Language

Locale strings live in `utils/i18n.js`. The selected language is stored in local settings as `locale` (`zh` | `en`).

## Local development notes

- WeChat DevTools may block `localhost` requests when URL validation is enabled. Disable domain validation for local debugging or expose WeKnora through an HTTPS development domain.
- In production, configure the request domain in the WeChat MP admin console.
- The Mini Program does not yet support Agent selection, file upload, image rendering, Wiki management, or full Agent tool-process display.

## Test

```bash
cd miniprogram
npm test
```
