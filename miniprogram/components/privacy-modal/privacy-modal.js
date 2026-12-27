const { getMessages, getLocale, t } = require("../../utils/i18n");

Component({
  data: {
    showPrivacy: false,
    privacyTitle: "",
    privacyDesc: "",
    privacyAgree: "",
    privacyDisagree: "",
    privacyContract: ""
  },

  attached() {
    this.refreshI18n();
    this.register();
  },

  detached() {
    this.unregister();
  },

  methods: {
    register() {
      const app = getApp();
      this._cb = (show) => this.setData({ showPrivacy: Boolean(show) });
      app.showPrivacyModalCallback = this._cb;
    },

    unregister() {
      const app = getApp();
      if (app && app.showPrivacyModalCallback === this._cb) {
        app.showPrivacyModalCallback = null;
      }
    },

    refreshI18n() {
      const m = getMessages(getLocale());
      this.setData({
        privacyTitle: m.privacyTitle,
        privacyDesc: m.privacyDesc,
        privacyAgree: m.privacyAgree,
        privacyDisagree: m.privacyDisagree,
        privacyContract: m.privacyContract
      });
    },

    noop() {},

    openPrivacyContract() {
      if (typeof wx.openPrivacyContract === "function") {
        wx.openPrivacyContract({
          fail: () => wx.showToast({ title: t("loadFailed"), icon: "none" })
        });
      }
    },

    onAgreePrivacy() {
      this.setData({ showPrivacy: false });
      const app = getApp();
      if (app && app.resolvePrivacy) {
        app.resolvePrivacy({ buttonId: "agree-privacy-btn", event: "agree" });
      }
    },

    onDisagreePrivacy() {
      this.setData({ showPrivacy: false });
      const app = getApp();
      if (app && app.resolvePrivacy) {
        app.resolvePrivacy({ event: "disagree" });
      }
    }
  }
});
