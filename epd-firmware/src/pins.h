// ============================================================
// 引脚映射常量（已实机确认，见设计文档 §10.3-C）
// 屏幕：7.5 寸三色 800×480，驱动 IC GD7965（GxEPD2_750c_Z08）
// 主控：ESP32-C3
// ============================================================
#ifndef PINS_H
#define PINS_H

// —— 墨水屏 SPI 五线 ——
// 关键：CLK=IO4 / MOSI=IO6 / CS=IO7 恰为 ESP32-C3 默认 SPI 引脚
// （SCK=4 / MOSI=6 / SS=7），因此必须使用 GxEPD2 默认 SPI，
// 禁止自定义 SPIClass(FSPI)，否则实例化驱动类时看门狗崩溃（设计文档 §10.3-E）。
#define EPD_CLK   4   // SPI 时钟
#define EPD_MOSI  6   // SPI 数据
#define EPD_CS    7   // 片选
#define EPD_DC    2   // 数据/命令
#define EPD_RST   8   // 复位
#define EPD_BUSY  10  // 忙信号

// —— 交互按键（IO3 丝印 = GPIO3，按下接 GND，低电平触发）——
#define KEY_IO3   3   // INPUT_PULLUP，按下读 LOW

// —— 电量检测（ADC 分压接 GPIO0 = ADC1_CH0，分压比 2，用校准毫伏换算）——
#define BAT_ADC_PIN  0

// —— 屏幕分辨率 ——
#define EPD_WIDTH   800
#define EPD_HEIGHT  480

// —— GxEPD2 分页模板 page_height ——
// 必须用小值（16），禁用 ::HEIGHT（全屏缓冲会在 320KB SRAM 上 OOM，设计文档 §10.3-E）
#define EPD_PAGE_HEIGHT 16

#endif // PINS_H
