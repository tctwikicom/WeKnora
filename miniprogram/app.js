const { ensureLogin } = require("./utils/request");
const { STORAGE_KEY } = require("./utils/config");

App({
  // 隐私授权回调：由 wx.onNeedPrivacyAuthorization 注入，页面弹窗同意/拒绝后调用
  privacyResolve: null,
  // 页面注册的弹窗回调，签名 (show: boolean, referrer?: string) => void
  showPrivacyModalCallback: null,

  onLaunch() {
    const settings = wx.getStorageSync(STORAGE_KEY);
    if (!settings) {
      wx.setStorageSync(STORAGE_KEY, {
        selectedKnowledgeBaseId: "",
        locale: "zh"
      });
    }

    // 启动后静默换取 BFF 票据；失败不阻断页面，后续受保护请求会再触发登录。
    ensureLogin().catch((error) => {
      console.warn("[bff] pre-login failed", error);
    });

    // 监听隐私接口拦截：chooseMedia / 剪贴板等被拦截时触发，由当前页面弹自定义协议框
    if (typeof wx.onNeedPrivacyAuthorization === "function") {
      wx.onNeedPrivacyAuthorization((resolve, eventInfo) => {
        const referrer = eventInfo && eventInfo.referrer;
        console.log("[privacy] intercepted:", referrer);
        this.privacyResolve = resolve;
        if (typeof this.showPrivacyModalCallback === "function") {
          this.showPrivacyModalCallback(true, referrer);
        }
      });
    }
  },

  // 页面弹窗结果回传给微信底层放行或拒绝
  resolvePrivacy(decision) {
    if (this.privacyResolve) {
      try {
        this.privacyResolve(decision);
      } catch (error) {
        console.warn("[privacy] resolve failed", error);
      }
    }
    this.privacyResolve = null;
  }
});
