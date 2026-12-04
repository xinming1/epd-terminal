// ============================================================
// 中文字库声明（T12 决策，T16 确认）
//
// 字库：文泉驿 16 点阵全量 gb2312（7539 字，~301KB）
// 来源：U8g2 库 2.36.19 自带（clib/u8g2_fonts.c，在 U8G2_USE_LARGE_FONTS 宏下编译）。
//
// 关键结论（T12，已确认，勿重复劳动）：
//   1. 字库编译进固件 .rodata 段（Flash mmap 直读，不占 RAM）。
//   2. 字库符号 u8g2_font_wqy16_t_gb2312 由 U8g2 库提供，
//      本头文件仅做「可读别名」声明，方便项目内引用。
//   3. 不要从 GitHub 重复下载字库文件——U8g2 库已自带。
//   4. 不要重复声明字体（避免 multiple definition）。
//
// 编译要求：-DU8G2_USE_LARGE_FONTS（启用大字体段）。
// 注意：首次编译会触发 U8g2 库 clib/u8g2_fonts.c（45 万行）编译，
//       耗时约 20~30 分钟，属一次性成本，之后增量编译快。
// ============================================================
#ifndef FONT_CHINESE_H
#define FONT_CHINESE_H

#include <stdint.h>

// 全量中文字库（7539 字），由 U8g2 库 clib/u8g2_fonts.c 提供
extern const uint8_t u8g2_font_wqy16_t_gb2312[];

#endif // FONT_CHINESE_H
