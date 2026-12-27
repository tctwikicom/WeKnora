const {
  getSettings,
  getAuth,
  saveAuth,
  clearAuth,
  clearToken,
  isLoggedIn,
  isLoggedOut,
  markLoggedOut,
  clearLoggedOut
} = require("./config");
const { t } = require("./i18n");


// redirectToLogin 唤起当前页面内嵌的 login-sheet 登录弹层。
function redirectToLogin() {
  const app = getApp();
  if (app && typeof app.showLoginSheet === "function") {
    app.showLoginSheet();
  }
}

// requireLogin 操作前判断登录态：未登录则自动跳登录页并返回 false。
function requireLogin() {
  if (isLoggedIn()) {
    return true;
  }
  redirectToLogin();
  return false;
}

// maskPhone 把 11 位手机号格式化为 139****1063 的脱敏形式。
function maskPhone(phone) {
  const p = (phone || "").replace(/\s/g, "");
  if (p.length !== 11) {
    return p;
  }
  return `${p.slice(0, 3)}****${p.slice(7)}`;
}

// 内置“快速问答”智能体 ID。小程序暂无智能体选择入口，固定跟随该智能体，
// 使其模型/引用开关等配置与 Web 端切换到 Quick Answer 时一致。
const DEFAULT_AGENT_ID = "builtin-quick-answer";

function createRequestId() {
  return `mp-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function decodeUtf8(arrayBuffer) {
  if (!arrayBuffer) {
    return "";
  }
  if (typeof TextDecoder !== "undefined") {
    try {
      return new TextDecoder("utf-8", { fatal: false }).decode(arrayBuffer);
    } catch (error) {
      // fall through to manual decoder
    }
  }

  const bytes = new Uint8Array(arrayBuffer);
  let result = "";
  let i = 0;
  while (i < bytes.length) {
    const byte = bytes[i];
    let codePoint;
    let length;

    if (byte < 0x80) {
      codePoint = byte;
      length = 1;
    } else if (byte >> 5 === 0x06) {
      codePoint = ((byte & 0x1f) << 6) | (bytes[i + 1] & 0x3f);
      length = 2;
    } else if (byte >> 4 === 0x0e) {
      codePoint =
        ((byte & 0x0f) << 12) |
        ((bytes[i + 1] & 0x3f) << 6) |
        (bytes[i + 2] & 0x3f);
      length = 3;
    } else if (byte >> 3 === 0x1e) {
      codePoint =
        ((byte & 0x07) << 18) |
        ((bytes[i + 1] & 0x3f) << 12) |
        ((bytes[i + 2] & 0x3f) << 6) |
        (bytes[i + 3] & 0x3f);
      length = 4;
    } else {
      i += 1;
      continue;
    }

    if (i + length > bytes.length) {
      break;
    }

    if (codePoint > 0xffff) {
      codePoint -= 0x10000;
      result += String.fromCharCode(
        0xd800 + (codePoint >> 10),
        0xdc00 + (codePoint & 0x3ff)
      );
    } else {
      result += String.fromCharCode(codePoint);
    }
    i += length;
  }
  return result;
}

function decodeJwtExp(token) {
  if (!token || token.split(".").length !== 3) {
    return 0;
  }
  try {
    const payload = token.split(".")[1].replace(/-/g, "+").replace(/_/g, "/");
    const padded = payload + "=".repeat((4 - (payload.length % 4)) % 4);
    const json = decodeURIComponent(
      escape(atob(padded))
        .split("")
        .map((char) => `%${`00${char.charCodeAt(0).toString(16)}`.slice(-2)}`)
        .join("")
    );
    return Number(JSON.parse(json).exp) || 0;
  } catch (error) {
    return 0;
  }
}

function isTokenExpired(auth) {
  const exp = decodeJwtExp(auth.token);
  if (!exp) {
    return false;
  }
  return Date.now() >= exp * 1000 - 30 * 1000;
}

function rawWxRequest(options) {
  return new Promise((resolve, reject) => {
    const task = wx.request({
      url: options.url,
      method: options.method || "GET",
      data: options.data,
      header: options.header || {},
      timeout: options.timeout || 60000,
      enableChunked: Boolean(options.enableChunked),
      responseType: options.responseType || "text",
      dataType: options.dataType || "json",
      useHighPerformanceMode: false,
      success(response) {
        resolve(response);
      },
      fail(error) {
        reject(new Error(error.errMsg || "Network request failed."));
      }
    });

    if (options.onHeaders && task && typeof task.onHeadersReceived === "function") {
      task.onHeadersReceived((res) => {
        options.onHeaders(res && res.header);
      });
    }

    if (options.onChunk && task && typeof task.onChunkReceived === "function") {
      task.onChunkReceived((chunk) => {
        try {
          options.onChunk(decodeUtf8(chunk.data));
        } catch (error) {
          console.error("[stream] chunk decode failed", error);
        }
      });
    }

    if (options.taskRef) {
      options.taskRef.task = task;
    }
  });
}

function buildHeaders(settings, extra = {}) {
  const header = {
    "Content-Type": "application/json",
    "X-Request-ID": createRequestId(),
    ...extra
  };

  if (settings.token) {
    header["X-BFF-Token"] = settings.token;
  }

  return header;
}

function normalizeError(response) {
  const data = (response && response.data) || {};
  const errorObj = data.error || {};
  const message =
    errorObj.message ||
    data.message ||
    (response && response.statusCode
      ? `HTTP ${response.statusCode}`
      : "Request failed");
  const error = new Error(message);
  error.statusCode = response && response.statusCode;
  error.data = data;
  return error;
}

// wxLogin 用 wx.login 拿到的临时 code 调 BFF 换取外部用户票据。
// AppSecret 只在 BFF 服务端使用，小程序不接触。
function wxLogin() {
  return new Promise((resolve, reject) => {
    wx.login({
      success: (res) => {
        if (!res.code) {
          reject(new Error(t("loginFailed")));
          return;
        }
        const settings = getSettings();
        rawWxRequest({
          url: `${settings.baseUrl}/api/v1/wemini/auth/wechat-login`,
          method: "POST",
          data: { code: res.code },
          header: { "Content-Type": "application/json" }
        })
          .then((response) => {
            if (response.statusCode < 200 || response.statusCode >= 300) {
              reject(normalizeError(response));
              return;
            }
            const body = response.data || {};
            const data = body.data || {};
            if (!body.success || !data.token) {
              reject(new Error(t("loginFailed")));
              return;
            }
            saveAuth({
              token: data.token,
              externalUserId: data.external_user_id || "",
              expiresAt: data.expires_at || decodeJwtExp(data.token) * 1000
            });
            resolve(data.token);
          })
          .catch(reject);
      },
      fail: () => reject(new Error(t("loginFailed")))
    });
  });
}

// ensureLogin 确保本地有未过期票据；缺失或过期时静默重新登录。
// 用户主动退出后禁止静默登录，只有显式传 force（用户点击登录）才允许换票。
async function ensureLogin(force) {
  if (!force && isLoggedOut()) {
    throw new Error(t("loginRequired"));
  }
  const auth = getAuth();
  if (auth.token && !isTokenExpired(auth)) {
    return auth.token;
  }
  await wxLogin();
}

async function request(path, options = {}) {
  const settings = getSettings();
  if (!settings.baseUrl) {
    throw new Error(t("missingBaseUrl"));
  }

  await ensureLogin();

  const execute = async (retryAfterRefresh) => {
    const current = getSettings();
    const response = await rawWxRequest({
      url: `${current.baseUrl}${path}`,
      method: options.method || "GET",
      data: options.data,
      header: buildHeaders(current, options.header),
      timeout: options.timeout
    });

    if (response.statusCode >= 200 && response.statusCode < 300) {
      return response.data;
    }

    const error = normalizeError(response);
    if (response.statusCode === 401 && !retryAfterRefresh) {
      // 票据失效：只清失效 token，保留用户授权资料，刷新票据后重试一次。
      clearToken();
      await ensureLogin();
      return execute(true);
    }

    if (response.statusCode === 401) {
      clearToken();
      error.code = "AUTH_REQUIRED";
      redirectToLogin();
    }
    throw error;
  };

  return execute(false);
}

function requestStream(path, options = {}) {
  const taskRef = {};
  let chunkCount = 0;
  let rejectAbort;

  const promise = new Promise((resolve, reject) => {
    rejectAbort = reject;
    (async () => {
      const settings = getSettings();
      if (!settings.baseUrl) {
        reject(new Error(t("missingBaseUrl")));
        return;
      }

      try {
        await ensureLogin();

        const streamHeaders = {
          Accept: "text/event-stream",
          "Cache-Control": "no-cache",
          Connection: "keep-alive"
        };

        const current = getSettings();
        const response = await rawWxRequest({
          url: `${current.baseUrl}${path}`,
          method: options.method || "POST",
          data: options.data,
          header: buildHeaders(current, { ...options.header, ...streamHeaders }),
          timeout: options.timeout || 300000,
          enableChunked: true,
          dataType: "text",
          onHeaders(headers) {
            console.log("[stream] headers", headers);
          },
          onChunk(chunk) {
            chunkCount += 1;
            if (chunkCount === 1) {
              console.log("[stream] first chunk received, len=", (chunk || "").length);
            }
            options.onChunk && options.onChunk(chunk);
          },
          taskRef
        });

        console.log("[stream] total chunks=", chunkCount);

        if (response.statusCode < 200 || response.statusCode >= 300) {
          const error = normalizeError(response);
          if (response.statusCode === 401) {
            clearToken();
            error.code = "AUTH_REQUIRED";
            redirectToLogin();
          }
          reject(error);
          return;
        }
        resolve(response.data);
      } catch (error) {
        reject(error);
      }
    })();
  });

  return {
    promise,
    abort() {
      if (taskRef.task && typeof taskRef.task.abort === "function") {
        taskRef.task.abort();
      }
      rejectAbort(new Error("aborted"));
    }
  };
}

function logout() {
  clearAuth();
  markLoggedOut();
}

function listKnowledgeBases() {
  return request("/api/v1/knowledge-bases");
}

function createKnowledgeFromURL(knowledgeBaseId, url, enableMultimodel) {
  return request(`/api/v1/knowledge-bases/${knowledgeBaseId}/knowledge/url`, {
    method: "POST",
    data: {
      url,
      ...(enableMultimodel == null ? {} : { enable_multimodel: enableMultimodel })
    }
  });
}

function createSession(knowledgeBaseId) {
  return request("/api/v1/sessions", {
    method: "POST",
    data: knowledgeBaseId ? { knowledge_base_id: knowledgeBaseId } : {}
  });
}

function listSessions(page = 1, pageSize = 20) {
  const query = `page=${page}&page_size=${pageSize}`;
  return request(`/api/v1/sessions?${query}`);
}

function loadMessages(sessionId, limit = 50, beforeTime = "") {
  const before = beforeTime ? `&before_time=${encodeURIComponent(beforeTime)}` : "";
  return request(
    `/api/v1/messages/${sessionId}/load?limit=${limit}${before}`
  );
}

function deleteSession(sessionId) {
  return request(`/api/v1/sessions/${sessionId}`, { method: "DELETE" });
}

function renameSession(sessionId, title) {
  return request(`/api/v1/sessions/${sessionId}`, {
    method: "PUT",
    data: { title }
  });
}

function pinSession(sessionId) {
  return request(`/api/v1/sessions/${sessionId}/pin`, { method: "POST" });
}

function unpinSession(sessionId) {
  return request(`/api/v1/sessions/${sessionId}/pin`, { method: "DELETE" });
}

function clearSessionMessages(sessionId) {
  return request(`/api/v1/sessions/${sessionId}/messages`, { method: "DELETE" });
}

function batchDeleteSessions(ids) {
  return request("/api/v1/sessions/batch", {
    method: "DELETE",
    data: { ids }
  });
}

function knowledgeChat(sessionId, query, knowledgeBaseId) {
  const data = { query, agent_id: DEFAULT_AGENT_ID };
  if (knowledgeBaseId) {
    data.knowledge_base_ids = [knowledgeBaseId];
  }

  return request(`/api/v1/knowledge-chat/${sessionId}`, {
    method: "POST",
    data
  });
}

function stopSession(sessionId, messageId) {
  return request(`/api/v1/sessions/${sessionId}/stop`, {
    method: "POST",
    data: { message_id: messageId }
  });
}

// ---- wemini 渠道专属接口（后端挂在 /api/v1/wemini） ----

// getProfile 拉取当前小程序用户资料（昵称、头像、脱敏手机号）。
function getProfile() {
  return request("/api/v1/wemini/profile");
}

// updateProfile 部分更新昵称 / 头像；未传或为空的字段后端保持不变。
function updateProfile(payload) {
  const data = {};
  if (payload.nickname && payload.nickname.trim()) {
    data.nickname = payload.nickname.trim();
  }
  if (payload.avatar && payload.avatar.trim()) {
    data.avatar = payload.avatar.trim();
  }
  if (payload.unionId && payload.unionId.trim()) {
    data.union_id = payload.unionId.trim();
  }
  return request("/api/v1/wemini/profile", {
    method: "PATCH",
    data
  });
}

// bindPhone 消费微信 getPhoneNumber 回调里的动态 code；号码由服务端换取并加密入库，
// 回包仅含脱敏号码。客户端不发送明文手机号。
function bindPhone(code) {
  return request("/api/v1/wemini/profile/phone", {
    method: "POST",
    data: { code }
  });
}

// getUsage 拉取当前用户用量（当前 / 累计）。params 可传 { start, end }（北京时间自然日）。
function getUsage(params) {
  return request("/api/v1/wemini/usage", { data: params || {} });
}

// getUsageBill 拉取当前用户某天 Token 账单（按问答轮次汇总）；params 可传 { date: "YYYY-MM-DD" }，默认今天。
function getUsageBill(params) {
  return request("/api/v1/wemini/usage/bill", { data: params || {} });
}

// getUsageBillDays 拉取当前用户有消费的全部账单日期（新到旧）及每天总 Token。
function getUsageBillDays() {
  return request("/api/v1/wemini/usage/bill/days");
}

// applyProfile 把后端资料回填到本地登录态（脱敏手机号 / 头像）。
function applyProfile(data) {
  if (!data || isLoggedOut()) {
    return;
  }
  saveAuth({
    maskedPhone: data.masked_phone || "",
    avatar: data.avatar || "",
    nickname: data.nickname || ""
  });
}

// fetchProfile 拉取资料并回填本地登录态。
async function fetchProfile() {
  const resp = await getProfile();
  applyProfile((resp && resp.data) || {});
  return resp;
}

// loginByWechatPhone 一键授权登录：先确保有 BFF 票据，再用 getPhoneNumber 回调
// 里的动态 code 换号绑号，回包脱敏号写入本地。
async function loginByWechatPhone(code) {
  // 用户显式登录：允许换票；换票成功后清退出标记，绑定失败则恢复退出态。
  await ensureLogin(true);
  clearLoggedOut();
  try {
    const resp = await bindPhone(code);
    applyProfile((resp && resp.data) || {});
    return resp;
  } catch (error) {
    markLoggedOut();
    throw error;
  }
}

// loginWithPhoneMock 短信验证码登录的前端占位：后端短信通道就绪前，本地校验通过
// 即写入 mock 登录态；不向后端发送手机号或验证码。
function loginWithPhoneMock(phone) {
  clearLoggedOut();
  const masked = maskPhone(phone);
  saveAuth({
    token: `mock-${Date.now()}-${Math.random().toString(16).slice(2)}`,
    externalUserId: "",
    expiresAt: Date.now() + 24 * 3600 * 1000,
    maskedPhone: masked,
    avatar: "",
    isMock: true
  });
  return { masked_phone: masked };
}

// uploadAvatar 上传微信选择的头像图片（multipart），落盘到后端本地存储，
// 返回持久化资料（avatar 为可访问的头像 URL 或相对路径）。
function uploadAvatar(filePath) {
  return new Promise((resolve, reject) => {
    ensureLogin()
      .then(() => {
        const settings = getSettings();
        const header = { "X-Request-ID": createRequestId() };
        if (settings.token) {
          header["X-BFF-Token"] = settings.token;
        }
        wx.uploadFile({
          url: `${settings.baseUrl}/api/v1/wemini/profile/avatar`,
          filePath,
          name: "file",
          header,
          success(response) {
            if (response.statusCode < 200 || response.statusCode >= 300) {
              reject(normalizeError(response));
              return;
            }
            let body = response.data;
            try {
              body = typeof body === "string" ? JSON.parse(body) : body;
            } catch (error) {
              body = {};
            }
            if (!body || !body.success) {
              reject(normalizeError(response));
              return;
            }
            const profile = body.data || {};
            if (profile.avatar) {
              saveAuth({ avatar: profile.avatar });
            }
            resolve(profile);
          },
          fail(error) {
            reject(new Error(error.errMsg || "avatar upload failed"));
          }
        });
      })
      .catch(reject);
  });
}

// transcribeVoice 把一次录音上传到语音转写接口，返回后端识别出的文本。
// 转写结果用于填入输入框，由用户确认/编辑后再走正常文字提问流程。
function transcribeVoice(filePath, locale) {
  return new Promise((resolve, reject) => {
    ensureLogin()
      .then(() => {
        const settings = getSettings();
        if (!settings.baseUrl) {
          reject(new Error(t("missingBaseUrl")));
          return;
        }
        const header = { "X-Request-ID": createRequestId() };
        if (settings.token) {
          header["X-BFF-Token"] = settings.token;
        }
        const formData = { agent_id: DEFAULT_AGENT_ID };
        if (locale) {
          formData.locale = locale;
        }
        wx.uploadFile({
          url: `${settings.baseUrl}/api/v1/sessions/transcriptions`,
          filePath,
          name: "file",
          header,
          formData,
          success(response) {
            let body = response.data;
            try {
              body = typeof body === "string" ? JSON.parse(body) : body;
            } catch (error) {
              body = {};
            }
            if (response.statusCode < 200 || response.statusCode >= 300) {
              const error = normalizeError({
                statusCode: response.statusCode,
                data: body || {}
              });
              if (response.statusCode === 401) {
                clearToken();
                error.code = "AUTH_REQUIRED";
                redirectToLogin();
              }
              reject(error);
              return;
            }
            if (!body || !body.success) {
              reject(
                normalizeError({
                  statusCode: response.statusCode,
                  data: body || {}
                })
              );
              return;
            }
            resolve(body.data || {});
          },
          fail(error) {
            reject(new Error(error.errMsg || "voice upload failed"));
          }
        });
      })
      .catch(reject);
  });
}

// resolveAvatarUrl 把后端返回的头像引用补成 <image> 可加载的完整 URL；
// 已是 http(s) 链接原样返回，相对路径拼上 BFF 基地址。
function resolveAvatarUrl(avatar) {
  const value = (avatar || "").trim();
  if (!value) {
    return "";
  }
  if (/^https?:\/\//i.test(value)) {
    return value;
  }
  const settings = getSettings();
  return settings.baseUrl + value;
}

// 头像 URL -> 用户目录本地文件缓存，避免同一头像重复下载。
const avatarLocalCache = {};

// loadAvatarLocal 把头像转成 <image> 可用的本地路径。真机 image 组件不支持
// 加载 HTTP 图片（基础库 3.8.7 起开发版/体验版禁用），因此头像不能直接给
// 网络地址：经 wx.request 取 arraybuffer 写入用户目录后再渲染。
// 包内资源/本地路径原样返回；下载失败返回空串（调用方回退默认头像）。
function loadAvatarLocal(avatar) {
  const value = (avatar || "").trim();
  if (!value) {
    return Promise.resolve("");
  }
  // 包内资源不走网络。
  if (value.startsWith("/assets/")) {
    return Promise.resolve(value);
  }
  const url = resolveAvatarUrl(value);
  if (!/^https?:\/\//i.test(url)) {
    return Promise.resolve(url);
  }
  if (avatarLocalCache[url]) {
    return Promise.resolve(avatarLocalCache[url]);
  }
  return new Promise((resolve) => {
    wx.request({
      url,
      method: "GET",
      responseType: "arraybuffer",
      timeout: 30000,
      success: (res) => {
        if (res.statusCode < 200 || res.statusCode >= 300 || !res.data) {
          resolve("");
          return;
        }
        const header = res.header || {};
        const ext = extFromContentType(header["Content-Type"] || header["content-type"]);
        const suffix = url.replace(/[^a-zA-Z0-9]/g, "").slice(-24) || "avatar";
        const targetPath = `${wx.env.USER_DATA_PATH}/avatar_${suffix}.${ext}`;
        wx.getFileSystemManager().writeFile({
          filePath: targetPath,
          data: res.data,
          success: () => {
            avatarLocalCache[url] = targetPath;
            resolve(targetPath);
          },
          fail: () => resolve("")
        });
      },
      fail: () => resolve("")
    });
  });
}

// 消息图片句柄 -> 本地临时文件路径缓存，避免同一会话重复下载。
const messageImageCache = {};

function extFromContentType(contentType) {
  const type = (contentType || "").toLowerCase();
  if (type.includes("png")) return "png";
  if (type.includes("gif")) return "gif";
  if (type.includes("webp")) return "webp";
  return "jpg";
}

// fetchMessageImage 带 BFF 票据请求消息作用域文件接口，取 arraybuffer 写入
// 用户目录下的临时文件，返回 <image> 可加载的本地路径；失败返回空串，
// 图片静默降级为不显示，不打断历史消息加载。
function fetchMessageImage(sessionId, messageId, handle) {
  const ref = (handle || "").trim();
  if (!sessionId || !messageId || !ref) {
    return Promise.resolve("");
  }
  if (messageImageCache[ref]) {
    return Promise.resolve(messageImageCache[ref]);
  }

  return ensureLogin()
    .then(() => {
      const settings = getSettings();
      const filePath = encodeURIComponent(ref);
      const url = `${settings.baseUrl}/api/v1/sessions/${sessionId}/messages/${messageId}/files?file_path=${filePath}`;
      return rawWxRequest({
        url,
        method: "GET",
        header: buildHeaders(settings),
        responseType: "arraybuffer",
        timeout: 30000
      });
    })
    .then((response) => {
      if (response.statusCode < 200 || response.statusCode >= 300) {
        console.warn("[msg-img] http error", response.statusCode, url);
        return "";
      }
      const data = response.data;
      if (!data) {
        console.warn("[msg-img] empty body", response.statusCode, url);
        return "";
      }
      const ext = extFromContentType(
        response.header && (response.header["Content-Type"] || response.header["content-type"])
      );
      const safe = ref.replace(/[^a-zA-Z0-9]/g, "").slice(-24) || "img";
      const targetPath = `${wx.env.USER_DATA_PATH}/msg_${safe}.${ext}`;
      return new Promise((resolve) => {
        wx.getFileSystemManager().writeFile({
          filePath: targetPath,
          data,
          success: () => {
            messageImageCache[ref] = targetPath;
            resolve(targetPath);
          },
          fail: (err) => {
            console.warn("[msg-img] writeFile fail", targetPath, err && err.errMsg);
            resolve("");
          }
        });
      });
    })
    .catch((err) => {
      console.warn("[msg-img] request fail", url, err && err.errMsg);
      return "";
    });
}

function streamKnowledgeChat(sessionId, query, knowledgeBaseId, handlers = {}, images = []) {
  const data = { query, agent_id: DEFAULT_AGENT_ID };
  if (knowledgeBaseId) {
    data.knowledge_base_ids = [knowledgeBaseId];
  }
  if (images && images.length) {
    data.images = images.map((img) => ({ data: img.data || img }));
  }

  return requestStream(`/api/v1/knowledge-chat/${sessionId}`, {
    method: "POST",
    data,
    onChunk: handlers.onChunk
  });
}

module.exports = {
  request,
  requestStream,
  wxLogin,
  ensureLogin,
  requireLogin,
  redirectToLogin,
  logout,
  listKnowledgeBases,
  createKnowledgeFromURL,
  createSession,
  listSessions,
  loadMessages,
  deleteSession,
  renameSession,
  pinSession,
  unpinSession,
  clearSessionMessages,
  batchDeleteSessions,
  knowledgeChat,
  streamKnowledgeChat,
  stopSession,
  getProfile,
  updateProfile,
  bindPhone,
  getUsage,
  getUsageBill,
  getUsageBillDays,
  fetchProfile,
  loginByWechatPhone,
  loginWithPhoneMock,
  uploadAvatar,
  transcribeVoice,
  resolveAvatarUrl,
  loadAvatarLocal,
  fetchMessageImage
};
