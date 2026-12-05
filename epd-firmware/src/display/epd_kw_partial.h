// ============================================================
// GxEPD2_750c_Z08_KW —— 在 GxEPD2_750c_Z08 基础上增加「黑白快速局刷」
//
// 背景：
//   GxEPD2 自带的 GDEW075Z08 局刷走三色(KWR)模式 + 整套 ~17s 波形，
//   窗口外会发灰；大连佳显说明该系列三色屏「局刷仅支持黑白，约 1.5s」。
//
// 本实现：
//   · 面板设置 0x00 = 0x3F → KW(黑白)模式 + 波形取自寄存器(REG=1)，
//     不依赖 OTP（实测这颗三色屏 OTP 里没有局刷波形，用 0xE5 强制温度
//     会得到一条 ~30s 的长波形并把整屏刷粉）。
//   · 0x20~0x25 用 GxEPD2_750_T7 的局刷波形（约 1.5s）。黑→白是 0x5A，
//     白方向多推一截，才能把上一分钟的笔画打回白色。GDEY075Z08 那组
//     短脉冲（0x20/0x40）擦不干净，分钟数字会一层层叠在一起；小时不变，
//     所以看起来只有分钟是乱的。
//   · 0x82 = 0x26：这组波形配平用的 VCOM 直流（-2.0V）。
//   · 0x50 = 39 07 → 边框走 LUTBD，刷新后 NEW 拷到 OLD。
//   · 先把 OLD/NEW 两个平面整屏写成「全白」(两者相同 → 不驱动)，
//     再只在时钟窗口内写入真正的 OLD(旧时钟)/NEW(新时钟)。
//   · 刷新留在 0x91 窗口内，只扫时钟那几行。VCOM 是整屏公共电极，
//     窗口挡不住它；睡前把 0x82 写成 0 再断电，避免 -2.45V 留过整分钟。
//     不要改回 0x00=0x0F，那会从 OTP 把 -2.45V 装回来。
//   · 窗口外仍写成全白，避免 SRAM 里残留的红平面被误驱动刷粉。
//
// 约束：窗口内只能有黑/白（红色会丢失）；x、w 必须是 8 的倍数。
// 刷完后控制器停在 KW 模式、VCOM=0、深睡。下一次全刷的 _InitDisplay
// 会重新写 0x00=0x0F(KWR+OTP)、0x50=11 07。
// ============================================================
#ifndef EPD_KW_PARTIAL_H
#define EPD_KW_PARTIAL_H

#include <GxEPD2_3C.h>
#include "../diag/diag_log.h"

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
    _writeCommand(0x82);  // VCOM_DC：T7 这组波形的配平值，-2.0V
    _writeData(0x26);
    _writeCommand(0x50);  // VCOM AND DATA INTERVAL：LUTBD，刷新后 NEW 拷到 OLD
    _writeData(0x39);
    _writeData(0x07);
    _writeCommand(0x60);  // TCON
    _writeData(0x22);

    // —— 局刷波形（GxEPD2_750_T7：T1=30 T2=5 T3=30 T4=5，能把旧笔画打白）——
    _writeLut(0x20, 0x00);  // LUTC
    _writeLut(0x21, 0x00);  // LUTWW
    _writeLut(0x22, 0x5A);  // LUTKW（黑→白，01 01 10 10，白方向多一截）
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

    // —— 3) 只刷新时钟窗口（OLD≠NEW 的像素被驱动，窗口外的红字不扫）——
    _writeCommand(0x91);
    _setWindow(x, y, w, h);
    unsigned long t0 = millis();
    _writeCommand(0x12);
    _waitWhileBusy("kwPartialUpdate", 5000);
    unsigned long elapsed = millis() - t0;
    _writeCommand(0x92);

    const bool partial_ok = elapsed < kPartialMaxMs;
    Serial.printf("[epd] 局刷窗口 x=%d y=%d w=%d h=%d，波形 %lums（%s）\n",
                  (int)x, (int)y, (int)w, (int)h, elapsed,
                  partial_ok ? "正常，约 1.5s" : "偏长，可能波形不对");
    epd::diagNotef(partial_ok ? epd::LogLevel::Info : epd::LogLevel::Warn, "epd",
                   "partial %lums %s", elapsed, partial_ok ? "ok" : "slow");
    shutdownForSleep();
    return partial_ok;
  }

  // 局刷把 VCOM 留在 0x26（-2.0V）。升压还开着的时候先把 0x82 写成 0，
  // 再 0x02 等 BUSY、0x07 0xA5。不要先写 0x00=0x0F：那会从 OTP 把 -2.45V 装回来，
  // 40ms 断电放不掉，红粒子在这一分钟的睡眠里继续漂。
  // 不要在这之后拉低 RST：硬件复位会退出深度睡眠。
  void shutdownForSleep() {
    if (_hibernating) {
      Serial.println("[epd] 关断跳过：控制器已在深睡，不再发 0x02/0x07");
      epd::diagNote(epd::LogLevel::Info, "epd", "shutdown skip hibernating");
      return;
    }
    const int busy_before = (_busy >= 0) ? digitalRead(_busy) : -1;
    Serial.printf("[epd] 关断：VCOM 收到 0，当时 BUSY=%d（0=忙） power_on=%d\n",
                  busy_before, _power_is_on ? 1 : 0);
    _writeCommand(0x82);  // VCOM_DC = 0V。升压仍开时放大器才会真正把公共电极拉回 0
    _writeData(0x00);
    if (_power_is_on) delay(20);
    const uint32_t t0 = millis();
    _writeCommand(0x02);  // power off
    _waitWhileBusy("_PowerOff", power_off_time);
    const uint32_t off_ms = millis() - t0;
    _power_is_on = false;
    const int busy_after = (_busy >= 0) ? digitalRead(_busy) : -1;
    if (_rst >= 0) {
      _writeCommand(0x07);  // deep sleep
      _writeData(0xA5);
      _hibernating = true;
    }
    // 断电等待若接近 0，BUSY 可能没拉忙，关断序列未必执行完。
    Serial.printf("[epd] 断电等了 %ums，结束后 BUSY=%d，已发 0x07 0xA5（VCOM=0）\n",
                  off_ms, busy_after);
    epd::diagNotef(off_ms == 0 ? epd::LogLevel::Warn : epd::LogLevel::Info, "epd",
                   "off %ums BUSY %d->%d vcom0", off_ms, busy_before, busy_after);
  }

  // 局刷最长允许耗时（正常约 1.5s；超过说明波形不对，应停用局刷）
  static const unsigned long kPartialMaxMs = 8000;

 private:
  // 写 42 字节波形表：第一组 {电压, 30, 5, 30, 5, 1}，其余补 0。
  // 与 GxEPD2_750_T7 的局刷波形一致。0x5A 的四拍是 01 01 10 10，白方向更长，
  // 用来擦掉旧数字；电压换成 0x20/0x40 的短脉冲时，旧笔画会留在屏上。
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
