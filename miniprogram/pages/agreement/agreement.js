const { getLocale } = require("../../utils/i18n");

// 协议正文为占位内容，正式发布前需由法务/业务补充完整条款。
const CONTENT = {
  zh: {
    service: {
      title: "维娜拉服务协议",
      paragraphs: [
        "欢迎使用维娜拉智能问答服务。本协议说明您使用本小程序时所享有的权利与需遵守的规则。",
        "账号：您通过手机号授权登录后，账号与您的手机号绑定。请妥善保管本人手机，因主动泄露或手机遗失造成的损失由您自行承担。",
        "服务内容：我们基于人工智能模型为您提供问答、知识检索等服务，生成内容仅供参考，不构成医疗、法律、投资等专业建议。",
        "行为规范：您不得利用本服务从事违法违规、侵害他人权益或干扰服务正常运行的行为。",
        "我们可能根据产品发展调整或更新服务内容与相关规则，更新后将在小程序页面公示。"
      ]
    },
    privacy: {
      title: "隐私政策",
      paragraphs: [
        "我们仅收集为提供服务所必需的信息：手机号（用于账号登录与身份识别）、您主动上传的头像。",
        "手机号等敏感信息在服务端加密存储，页面仅展示脱敏号码。",
        "未经您同意，我们不会向第三方共享您的个人信息，法律法规另有规定的除外。",
        "您可以通过退出登录解除本地账号关联；如需删除账号信息，可联系客服处理。",
        "本政策为占位版本，正式发布前将补充完整的信息收集、使用与保护条款。"
      ]
    }
  },
  en: {
    service: {
      title: "WeKnora Service Agreement",
      paragraphs: [
        "Welcome to WeKnora AI Q&A. This agreement explains your rights and the rules you need to follow when using this mini program.",
        "Account: After you sign in with your phone number, your account is bound to that number. Please keep your phone secure; you are responsible for losses caused by disclosure or loss of the device.",
        "Service: We provide Q&A and knowledge retrieval powered by AI models. Generated content is for reference only and does not constitute medical, legal, or investment advice.",
        "You must not use this service for illegal activities, infringement, or any behavior that disrupts normal operation.",
        "We may adjust or update the service and these rules as the product evolves; updates will be announced in the mini program."
      ]
    },
    privacy: {
      title: "Privacy Policy",
      paragraphs: [
        "We only collect information required to provide the service: your phone number (for sign-in and identification) and the avatar you upload.",
        "Sensitive information such as phone numbers is encrypted on the server; only a masked number is shown in the interface.",
        "We do not share your personal information with third parties without your consent, except as required by law.",
        "You can sign out to disconnect the local account. Contact support to request account removal.",
        "This policy is a placeholder. A complete collection, usage, and protection section will be added before release."
      ]
    }
  }
};

Page({
  data: {
    title: "",
    paragraphs: []
  },

  onLoad(options) {
    const type = options.type === "privacy" ? "privacy" : "service";
    const locale = getLocale();
    const pack = (CONTENT[locale] || CONTENT.zh)[type];
    this.setData({ title: pack.title, paragraphs: pack.paragraphs });
    wx.setNavigationBarTitle({ title: pack.title });
  },

  onShow() {
    const privacy = this.selectComponent("#privacyModal");
    if (privacy) {
      privacy.register();
    }
  }
});
