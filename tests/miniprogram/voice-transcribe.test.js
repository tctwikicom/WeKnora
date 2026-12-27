const assert = require("node:assert/strict");
const test = require("node:test");
const { transcribeVoice } = require("../../miniprogram/utils/request");

function mockWx(uploadFile) {
  return {
    getStorageSync(key) {
      if (key === "elara_auth") {
        return { token: "bff-token", maskedPhone: "138****0000", expiresAt: Date.now() + 3600000 };
      }
      if (key === "elara_settings") {
        return { locale: "zh" };
      }
      return {};
    },
    setStorageSync() {},
    showToast() {},
    uploadFile
  };
}

test("transcribeVoice uploads audio to the transcriptions endpoint", async () => {
  const originalWx = global.wx;
  let captured;
  try {
    global.wx = mockWx((options) => {
      captured = options;
      options.success({
        statusCode: 200,
        data: JSON.stringify({ success: true, data: { text: "你好", duration: 1.2 } })
      });
    });

    const result = await transcribeVoice("/tmp/voice.mp3", "zh-CN");

    assert.equal(captured.url, "http://192.168.0.105:8090/api/v1/sessions/transcriptions");
    assert.equal(captured.name, "file");
    assert.equal(captured.filePath, "/tmp/voice.mp3");
    assert.equal(captured.header["X-BFF-Token"], "bff-token");
    assert.equal(captured.header["Content-Type"], undefined);
    assert.equal(captured.formData.agent_id, "builtin-quick-answer");
    assert.equal(captured.formData.locale, "zh-CN");
    assert.equal(result.text, "你好");
  } finally {
    global.wx = originalWx;
  }
});

test("transcribeVoice surfaces backend errors", async () => {
  const originalWx = global.wx;
  try {
    global.wx = mockWx((options) => {
      options.success({
        statusCode: 400,
        data: JSON.stringify({
          success: false,
          error: { message: "voice input is not enabled" }
        })
      });
    });

    await assert.rejects(
      transcribeVoice("/tmp/voice.mp3", "zh-CN"),
      /voice input is not enabled/
    );
  } finally {
    global.wx = originalWx;
  }
});
