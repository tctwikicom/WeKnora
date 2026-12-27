const { getSettings, isLoggedIn, getAuth } = require("../../utils/config");
const { applyNavTitle, applyTabBar, getLocale, getMessages, t } = require("../../utils/i18n");
const {
  getUsage,
  fetchProfile,
  loadAvatarLocal,
  requireLogin
} = require("../../utils/request");

function buildRangeOptions() {
  return [
    { key: "all", label: t("rangeAll") },
    { key: "3d", label: t("range3d") },
    { key: "7d", label: t("range7d") },
    { key: "30d", label: t("range30d") },
    { key: "custom", label: t("rangeCustom") }
  ];
}

function pad2(n) {
  return String(n).padStart(2, "0");
}

// 北京时间日期（YYYY-MM-DD）：与设备时区无关，offsetDays 为相对今天的天数偏移。
function beijingDateKey(offsetDays) {
  const shifted = new Date(Date.now() + 8 * 60 * 60 * 1000 + offsetDays * 24 * 60 * 60 * 1000);
  return `${shifted.getUTCFullYear()}-${pad2(shifted.getUTCMonth() + 1)}-${pad2(shifted.getUTCDate())}`;
}

// Token 数字统一三位分节（千分位逗号），不依赖 toLocaleString 的引擎差异。
function formatTokens(n) {
  const num = Number(n);
  const value = Number.isFinite(num) ? Math.round(num) : 0;
  const sign = value < 0 ? "-" : "";
  const digits = String(Math.abs(value));
  return sign + digits.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

// 数字过长时按内容宽度缩小字号：右侧留出箭头位后卡片内容宽约 580rpx，粗体数字约 0.62em、逗号约 0.32em，
// 不换行、不截断，字号下限 24rpx。
const NUMBER_BASE_FONT = 76;
const NUMBER_MAX_WIDTH = 570;
const NUMBER_MIN_FONT = 24;

function fitNumberFont(text) {
  const str = String(text || "0");
  let widthEm = 0;
  for (let i = 0; i < str.length; i += 1) {
    widthEm += str[i] === "," ? 0.32 : 0.62;
  }
  if (widthEm <= 0) {
    return NUMBER_BASE_FONT;
  }
  const fitted = Math.floor((NUMBER_MAX_WIDTH - str.length) / widthEm);
  return Math.max(NUMBER_MIN_FONT, Math.min(NUMBER_BASE_FONT, fitted));
}

Page({
  data: {
    loggedIn: false,
    avatar: "",
    phone: "",
    nickname: "",
    nicknameUnset: "",
    rangeOptions: [],
    currentRange: "all",
    customStart: "",
    customEnd: "",
    todayText: "0",
    totalText: "0",
    todayFont: NUMBER_BASE_FONT,
    totalFont: NUMBER_BASE_FONT,
    // 文案
    settingsTitle: "",
    loginEntry: "",
    loginEntrySub: "",
    profileEditHint: "",
    defaultAvatarText: "",
    usageToday: "",
    usageMore: "",
    usageTotal: "",
    rangeStart: "",
    rangeEnd: "",
    usageEmpty: ""
  },

  refreshI18n() {
    const locale = getLocale();
    const m = getMessages(locale);
    this.setData({
      settingsTitle: m.settingsTitle,
      loginEntry: m.loginEntry,
      loginEntrySub: m.loginEntrySub,
      profileEditHint: m.profileEditHint,
      defaultAvatarText: m.defaultAvatarText,
      rangeOptions: buildRangeOptions(),
      usageToday: m.usageToday,
      usageMore: m.usageMore,
      usageTotal: m.usageTotal,
      rangeStart: m.rangeStart,
      rangeEnd: m.rangeEnd,
      usageEmpty: m.usageEmpty,
      nicknameUnset: m.nicknameUnset
    });
    applyTabBar(locale);
    applyNavTitle("navSettings", locale);
  },

  async loadProfile() {
    if (!isLoggedIn()) {
      this.setData({ loggedIn: false, avatar: "", phone: "", nickname: "" });
      return;
    }
    try {
      await fetchProfile();
    } catch (error) {
      // 拉取失败时回退本地已存资料，不阻断页面
    }
    if (!isLoggedIn()) {
      this.setData({ loggedIn: false, avatar: "", phone: "", nickname: "" });
      return;
    }
    const auth = getAuth();
    this.setData({
      loggedIn: true,
      phone: auth.maskedPhone,
      nickname: auth.nickname || ""
    });
    // 头像经本地文件渲染：真机 <image> 不支持加载 HTTP 图片。
    const avatar = await loadAvatarLocal(auth.avatar);
    if (isLoggedIn()) {
      this.setData({ avatar });
    }
  },

  // 区间只作用于累计总量；今日用量固定为北京时间今日，由接口一并返回。
  buildUsageParams() {
    const range = this.data.currentRange;
    if (range === "all") {
      return {};
    }
    if (range === "custom") {
      if (!this.data.customStart || !this.data.customEnd) {
        return null;
      }
      return { start: this.data.customStart, end: this.data.customEnd };
    }
    const days = range === "3d" ? 3 : range === "7d" ? 7 : 30;
    return {
      start: beijingDateKey(-(days - 1)),
      end: beijingDateKey(0)
    };
  },

  async loadUsage() {
    if (!isLoggedIn()) {
      this.setData({ todayText: "0", totalText: "0", todayFont: NUMBER_BASE_FONT, totalFont: NUMBER_BASE_FONT });
      return;
    }
    const params = this.buildUsageParams();
    if (params === null) {
      this.setData({ totalText: "0", totalFont: NUMBER_BASE_FONT });
      return;
    }
    const seq = (this._usageSeq || 0) + 1;
    this._usageSeq = seq;
    try {
      const resp = await getUsage(params);
      if (seq !== this._usageSeq) {
        return;
      }
      const data = (resp && resp.data) || {};
      const todayText = formatTokens(data.today_tokens);
      const totalText = formatTokens(data.total_tokens);
      this.setData({
        todayText,
        totalText,
        todayFont: fitNumberFont(todayText),
        totalFont: fitNumberFont(totalText)
      });
    } catch (error) {
      if (seq !== this._usageSeq) {
        return;
      }
      this.setData({ todayText: "0", totalText: "0", todayFont: NUMBER_BASE_FONT, totalFont: NUMBER_BASE_FONT });
    }
  },

  // 整行点击：未登录弹出登录授权，已登录进入设置页（头像只在设置页修改）。
  onProfileTap() {
    if (!this.data.loggedIn) {
      requireLogin();
      return;
    }
    wx.navigateTo({ url: "/pages/setting/setting" });
  },

  // 今日 Token 用量卡片入口：进入 Token 账单（历史日期列表，按天查看明细）。
  openUsageBill() {
    wx.navigateTo({ url: "/pages/usage-bill/usage-bill" });
  },

  // 登录弹层成功回调：刷新资料与用量。
  onLoggedIn() {
    this.loadProfile();
    this.loadUsage();
  },

  onLoad() {
    this.refreshI18n();
    this.loadProfile();
    this.loadUsage();
  },

  onShow() {
    this.bindLoginSheet();
    getSettings();
    this.refreshI18n();
    this.loadProfile();
    this.loadUsage();
  },

  // 把当前页的登录弹层注册为全局属主，tabBar 切换后仍由可见页弹出。
  bindLoginSheet() {
    const sheet = this.selectComponent("#loginSheet");
    if (sheet) {
      getApp().showLoginSheet = () => sheet.open();
    }
    const privacy = this.selectComponent("#privacyModal");
    if (privacy) {
      privacy.register();
    }
  },

  onRangeTap(event) {
    const key = event.currentTarget.dataset.key;
    const update = { currentRange: key };
    if (key === "custom") {
      const today = beijingDateKey(0);
      if (!this.data.customStart) {
        update.customStart = today;
      }
      if (!this.data.customEnd) {
        update.customEnd = today;
      }
    }
    this.setData(update);
    this.loadUsage();
  },

  onCustomStartChange(event) {
    const start = event.detail.value;
    const update = { customStart: start };
    if (this.data.customEnd && start > this.data.customEnd) {
      update.customEnd = start;
    }
    this.setData(update);
    this.loadUsage();
  },

  onCustomEndChange(event) {
    const end = event.detail.value;
    const update = { customEnd: end };
    if (this.data.customStart && end < this.data.customStart) {
      update.customStart = end;
    }
    this.setData(update);
    this.loadUsage();
  },

  formatTokens,
  fitNumberFont
});
