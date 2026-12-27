// BFF 服务地址。正式发布前替换为小程序可访问的 HTTPS 域名，例如：
// const PRODUCTION_BASE_URL = "https://weknora.example.com";
// 默认指向本机 BFF 服务（与小程序原默认地址 localhost 同主机，端口 8090）。
const PRODUCTION_BASE_URL = "http://localhost:8090";

const STORAGE_KEY = "weknora_settings";
const AUTH_STORAGE_KEY = "weknora_auth";
// 用户主动退出标记：与票据分开存，clearAuth 不会清掉它，
// 用于阻止静默登录把“已退出”状态又写回登录态。
const LOGGED_OUT_KEY = "weknora_logged_out";

function normalizeBaseUrl(baseUrl) {
  if (!baseUrl || typeof baseUrl !== "string") {
    return "";
  }

  return baseUrl.trim().replace(/\/+$/, "");
}

function normalizeLocale(locale) {
  return locale === "en" ? "en" : "zh";
}

function getProductionBaseUrl() {
  return normalizeBaseUrl(PRODUCTION_BASE_URL);
}

function getAuth() {
  const stored = wx.getStorageSync(AUTH_STORAGE_KEY) || {};
  return {
    token: stored.token || "",
    externalUserId: stored.externalUserId || "",
    expiresAt: Number(stored.expiresAt) || 0,
    maskedPhone: stored.maskedPhone || "",
    avatar: stored.avatar || "",
    nickname: stored.nickname || "",
    // isMock 标记前端本地 mock 登录（短信验证码后端就绪前使用），不代表已接入后端。
    isMock: Boolean(stored.isMock)
  };
}

function saveAuth(auth = {}) {
  const current = getAuth();
  const next = {
    token: auth.token !== undefined ? auth.token : current.token,
    externalUserId:
      auth.externalUserId !== undefined
        ? auth.externalUserId
        : current.externalUserId,
    expiresAt:
      auth.expiresAt !== undefined ? auth.expiresAt : current.expiresAt,
    maskedPhone:
      auth.maskedPhone !== undefined ? auth.maskedPhone : current.maskedPhone,
    avatar: auth.avatar !== undefined ? auth.avatar : current.avatar,
    nickname:
      auth.nickname !== undefined ? auth.nickname : current.nickname,
    isMock: auth.isMock !== undefined ? Boolean(auth.isMock) : current.isMock
  };
  wx.setStorageSync(AUTH_STORAGE_KEY, next);
  return next;
}

// isLoggedOut 是否处于用户主动退出态。
function isLoggedOut() {
  return wx.getStorageSync(LOGGED_OUT_KEY) === true;
}

function markLoggedOut() {
  wx.setStorageSync(LOGGED_OUT_KEY, true);
}

function clearLoggedOut() {
  wx.removeStorageSync(LOGGED_OUT_KEY);
}

// 是否已登录：以本地是否存有脱敏手机号为准（token 由 wx.login 静默换取，不代表用户已授权）。
// 主动退出后一律视为未登录。
function isLoggedIn() {
  if (isLoggedOut()) {
    return false;
  }
  const auth = getAuth();
  return Boolean(auth.maskedPhone);
}

function clearAuth() {
  wx.removeStorageSync(AUTH_STORAGE_KEY);
}

// clearToken 仅清除失效的会话票据（token / openid / 过期时间），
// 保留已授权资料（脱敏手机号、头像、mock 标记）。票据 401 时不应清空用户授权态。
function clearToken() {
  const current = getAuth();
  wx.setStorageSync(AUTH_STORAGE_KEY, {
    token: "",
    externalUserId: "",
    expiresAt: 0,
    maskedPhone: current.maskedPhone,
    avatar: current.avatar,
    nickname: current.nickname,
    isMock: current.isMock
  });
}

function getSettings() {
  const stored = wx.getStorageSync(STORAGE_KEY) || {};
  const productionBaseUrl = getProductionBaseUrl();
  const auth = getAuth();
  return {
    baseUrl: productionBaseUrl || normalizeBaseUrl(stored.baseUrl || ""),
    selectedKnowledgeBaseId: stored.selectedKnowledgeBaseId || "",
    locale: normalizeLocale(stored.locale || "zh"),
    token: auth.token,
    externalUserId: auth.externalUserId,
    expiresAt: auth.expiresAt,
    productionLocked: Boolean(productionBaseUrl)
  };
}

function saveSettings(settings) {
  const current = getSettings();
  const nextLocale =
    settings.locale !== undefined && settings.locale !== null
      ? settings.locale
      : current.locale;
  const next = {
    selectedKnowledgeBaseId:
      settings.selectedKnowledgeBaseId !== undefined
        ? settings.selectedKnowledgeBaseId
        : current.selectedKnowledgeBaseId,
    locale: normalizeLocale(nextLocale)
  };
  wx.setStorageSync(STORAGE_KEY, next);
  return next;
}

module.exports = {
  STORAGE_KEY,
  AUTH_STORAGE_KEY,
  LOGGED_OUT_KEY,
  PRODUCTION_BASE_URL,
  getProductionBaseUrl,
  getAuth,
  saveAuth,
  clearAuth,
  clearToken,
  isLoggedIn,
  isLoggedOut,
  markLoggedOut,
  clearLoggedOut,
  getSettings,
  normalizeBaseUrl,
  normalizeLocale,
  saveSettings
};
