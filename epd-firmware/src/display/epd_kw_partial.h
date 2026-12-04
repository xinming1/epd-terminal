// ============================================================
// GxEPD2_750c_Z08_KW —— 在 GxEPD2_750c_Z08 基础上增加「黑白快速局刷」
//
// 背景：
//   GxEPD2 自带的 GDEW075Z08 局刷走三色(KWR)模式 + 整套 ~17s 波形，
//   窗口外会发灰；大连佳显说明该系列三色屏「局刷仅支持黑白，约 1.5s」。
//
// 本实现参考同为 GD7965 控制器的 7.5" 黑白屏 GxEPD2_750_T7 的局刷：
//   · 面板设置 0x00 = 0x3F → KW(黑白)模式 + 波形取自寄存器(REG=1)，
//     不依赖 OTP（实测这颗三色屏 OTP 里没有局刷波形，用 0xE5 强制温度
//     会得到一条 ~30s 的长波形并把整屏刷粉）。
//   · 0x20~0x25 写入自带的局刷波形（电荷平衡、约 1.5s）。
//   · 0x50 = 39 07 → N2OCP=1：刷新后 NEW 自动拷到 OLD。
//   · 整屏差分：先把 OLD/NEW 两个平面整屏写成「全白」(两者相同 → 不驱动)，
//     再只在时钟窗口内写入真正的 OLD(旧时钟)/NEW(新时钟)，
//     最后不用 0x91 窗口、直接整屏 0x12 刷新：只有 OLD≠NEW 的像素被驱动。
//     这样即使窗口外 SRAM 里残留的是三色全刷留下的红平面，也不会被误驱动
//     （上一版就是因为 NEW=红平面取反≈全黑、OLD=白，导致整屏被刷粉）。
//
// 约束：窗口内只能有黑/白（红色会丢失）；x、w 必须是 8 的倍数。
// 刷完后面板仍保持三色全刷所需的寄存器：下一次全刷的 _InitDisplay
// 会重新写 0x00=0x0F(KWR+OTP)、0x50=11 07，无需额外处理。
// ============================================================
#ifndef EPD_KW_PARTIAL_H
#define EPD_KW_PARTIAL_H

#include <GxEPD2_3C.h>

class GxEPD2_750c_Z08_KW : public GxEPD2_750c_Z08 {
 public:
  GxEPD2_750c_Z08_KW(int16_t cs, int16_t dc, int16_t rst, int16_t busy)
      : GxEPD2_750c_Z08(cs, dc, rst, busy) {}

  // 黑白快速局刷。
  //   x/w：8 的倍数；old_bits/new_bits：(w/8)*h 字节，MSB 在前，
  //   位 1 = 白、0 = 黑。old_bits 必须是该窗口「屏幕上当前实际显示的内容」。
  // 返回 true=成功；false=刷新耗时异常（BUSY 超过 kPartialMaxMs，波形不对）。
  bool kwPartialUpdate(int16_t x, int16_t y, int16_t w, int16_t h,
                       const uint8_t* old_bits, const uint8_t* new_bits) {
    if (old_bits == nullptr || new_bits == nullptr) return true;
    x -= x % 8;
    w = ((w + 7) / 8) * 8;
    if (x < 0 || y < 0 || w <= 0 || h <= 0) return true;
    if (x + w > (int16_t)WIDTH) w = (int16_t)WIDTH - x;
    if (y + h > (int16_t)HEIGHT) h = (int16_t)HEIGHT - y;
    if (w <= 0 || h <= 0) return true;

    if (_hibernating) _reset();

    // —— 基础寄存器 + KW 模式（波形取自寄存器）——
    _writeCommand(0x01);  // POWER SETTING
    _writeData(0x07);
    _writeData(0x07);
    _writeData(0x3f);
    _writeData(0x3f);
    _writeCommand(0x00);  // PANEL SETTING：KW 模式 + LUT 来自寄存器
    _writeData(0x3F);
    _writeCommand(0x61);  // 分辨率 800x480
    _writeData(WIDTH / 256);
    _writeData(WIDTH % 256);
    _writeData(HEIGHT / 256);
    _writeData(HEIGHT % 256);
    _writeCommand(0x15);
    _writeData(0x00);
    _writeCommand(0x50);  // VCOM AND DATA INTERVAL：LUTBD，N2OCP=1
    _writeData(0x39);
    _writeData(0x07);
    _writeCommand(0x60);  // TCON
    _writeData(0x22);

    // —— 自带局刷波形（取自 GxEPD2_750_T7，电荷平衡）——
    _writeLut(0x20, 0x00);  // LUTC
    _writeLut(0x21, 0x00);  // LUTWW
    _writeLut(0x22, 0x5A);  // LUTKW（黑→白）
    _writeLut(0x23, 0x84);  // LUTWK（白→黑）
    _writeLut(0x24, 0x00);  // LUTKK
    _writeLut(0x25, 0x00);  // LUTBD

    if (!_power_is_on) {
      _writeCommand(0x04);  // POWER ON
      _waitWhileBusy("_PowerOn", power_on_time);
      _power_is_on = true;
    }

    // —— 1) OLD/NEW 两个平面整屏写成全白（相同 → 不驱动）——
    _writeCommand(0x91);  // PARTIAL IN（仅用于限定写入地址范围）
    _setWindow(0, 0, (int16_t)WIDTH, (int16_t)HEIGHT);
    _writeCommand(0x10);
    _startTransfer();
    for (uint32_t i = 0; i < (uint32_t)WIDTH * HEIGHT / 8; i++) _transfer(0xFF);
    _endTransfer();
    _writeCommand(0x13);
    _startTransfer();
    for (uint32_t i = 0; i < (uint32_t)WIDTH * HEIGHT / 8; i++) _transfer(0xFF);
    _endTransfer();
    _writeCommand(0x92);  // PARTIAL OUT

    // —— 2) 窗口内写入真实 OLD / NEW ——
    const uint32_t total = (uint32_t)(w / 8) * (uint32_t)h;
    _writeCommand(0x91);
    _setWindow(x, y, w, h);
    _writeCommand(0x10);  // OLD
    _startTransfer();
    for (uint32_t i = 0; i < total; i++) _transfer(old_bits[i]);
    _endTransfer();
    _writeCommand(0x13);  // NEW
    _startTransfer();
    for (uint32_t i = 0; i < total; i++) _transfer(new_bits[i]);
    _endTransfer();
    _writeCommand(0x92);

    // —— 3) 整屏差分刷新（不进局刷模式：只有 OLD≠NEW 的像素被驱动）——
    unsigned long t0 = millis();
    _writeCommand(0x12);
    _waitWhileBusy("kwPartialUpdate", 5000);
    unsigned long elapsed = millis() - t0;

    // 断电（面板保持寄存器，下次全刷 _InitDisplay 会恢复三色模式）
    _writeCommand(0x02);
    _waitWhileBusy("_PowerOff", power_off_time);
    _power_is_on = false;

    return elapsed < kPartialMaxMs;
  }

  // 局刷最长允许耗时（正常约 1.5s；超过说明波形不对，应停用局刷）
  static const unsigned long kPartialMaxMs = 8000;

 private:
  // 写 42 字节波形表：第一组 6 字节 {volt, T1, T2, T3, T4, repeat}，其余补 0
  // （与 GxEPD2_750_T7 的局刷波形一致：T1=30, T2=5, T3=30, T4=5, repeat=1）
  void _writeLut(uint8_t cmd, uint8_t volt) {
    _writeCommand(cmd);
    const uint8_t first[6] = {volt, 30, 5, 30, 5, 1};
    for (uint8_t i = 0; i < 6; i++) _writeData(first[i]);
    for (uint8_t i = 6; i < 42; i++) _writeData(0x00);
  }

  // 设置 RAM 写入窗口（0x90），PT_SCAN=1
  void _setWindow(int16_t x, int16_t y, int16_t w, int16_t h) {
    const uint16_t xs = (uint16_t)x;
    const uint16_t xe = (uint16_t)(x + w - 1) | 0x0007;
    const uint16_t ys = (uint16_t)y;
    const uint16_t ye = (uint16_t)(y + h - 1);
    _writeCommand(0x90);
    _writeData(xs >> 8);
    _writeData(xs & 0xF8);
    _writeData(xe >> 8);
    _writeData(xe & 0xFF);
    _writeData(ys >> 8);
    _writeData(ys & 0xFF);
    _writeData(ye >> 8);
    _writeData(ye & 0xFF);
    _writeData(0x01);
  }
};

#endif // EPD_KW_PARTIAL_H
