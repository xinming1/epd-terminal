/*
 * 墨水屏点亮测试程序 v1.2
 * 目标：确定屏幕驱动 IC + 验证 GPIO 接线
 *
 * 已确认接线（ESP32-C3）：
 *   CLK  = IO4
 *   MOSI = IO6
 *   CS   = IO7
 *   DC   = IO2
 *   RST  = IO8
 *   BUSY = IO10
 *
 * 本版本适配 GxEPD2 库 1.6.9：
 *   - 只 include <GxEPD2_3C.h>（它会自动包含所有三色屏类）
 *   - 候选类只用库中确认存在的：750c_Z90 / 750c_Z08 / 750c / 583c_Z83
 *
 * 用法：
 *   1. 开发板选 "ESP32C3 Dev Module"
 *   2. 上传（失败则按住 BOOT 键插线/复位进下载模式）
 *   3. 串口监视器 115200
 *   4. 程序依次尝试各驱动类，屏幕出现图案即成功
 */

#include <SPI.h>
#include <GxEPD2_3C.h>

// ===== GPIO 定义 =====
#define EPD_CLK  4
#define EPD_MOSI 6
#define EPD_CS   7
#define EPD_DC   2
#define EPD_RST  8
#define EPD_BUSY 10

// 自定义 SPI 实例
SPIClass epdSPI(FSPI);

int testIndex = 0;
const int CANDIDATE_COUNT = 5;

const char* candidateNames[] = {
  "GxEPD2_750c_Z08       (7.5in 800x480 GD7965)",
  "GxEPD2_750c_GDEW075Z08(7.5in 800x480 GD7965)",
  "GxEPD2_750c           (7.5in 640x384 UC8179)",
  "GxEPD2_750c_Z90       (7.5in 880x528 SSD1677)",
  "GxEPD2_583c_Z83       (5.83in 648x480 GD7965)",
};

void setup() {
  Serial.begin(115200);
  delay(1000);

  Serial.println();
  Serial.println("========== 墨水屏驱动探测开始 ==========");
  Serial.print("共 ");
  Serial.print(CANDIDATE_COUNT);
  Serial.println(" 个候选驱动类，逐个尝试...");
  Serial.println("GPIO: CLK=4 MOSI=6 CS=7 DC=2 RST=8 BUSY=10");
  Serial.println();
}

void loop() {
  if (testIndex >= CANDIDATE_COUNT) {
    Serial.println();
    Serial.println("========== 全部候选已测试完 ==========");
    Serial.println("如果屏幕始终没有显示：");
    Serial.println("  1. 分辨率可能不是 800x480");
    Serial.println("  2. 某根 GPIO 接错（尤其 CLK/MOSI 或 RST/BUSY）");
    Serial.println("  3. 驱动 IC 不在候选列表（需查更多类名）");
    Serial.println();
    delay(30000);
    return;
  }

  Serial.println("----------------------------------------");
  Serial.print("尝试 [");
  Serial.print(testIndex + 1);
  Serial.print("/");
  Serial.print(CANDIDATE_COUNT);
  Serial.print("] : ");
  Serial.println(candidateNames[testIndex]);
  Serial.println("  -> 正在初始化 + 刷测试图案，请盯紧屏幕...");

  runCandidate(testIndex);

  Serial.println("  -> 本候选已试完。看屏幕是否有图案，3 秒后继续下一个。");
  testIndex++;
  delay(3000);
}

void runCandidate(int idx) {
  switch (idx) {
    case 0: {
      GxEPD2_3C<GxEPD2_750c_Z08, GxEPD2_750c_Z08::HEIGHT> display(
        GxEPD2_750c_Z08(EPD_CS, EPD_DC, EPD_RST, EPD_BUSY));
      drawAndRefresh(display);
      break;
    }
    case 1: {
      GxEPD2_3C<GxEPD2_750c_GDEW075Z08, GxEPD2_750c_GDEW075Z08::HEIGHT> display(
        GxEPD2_750c_GDEW075Z08(EPD_CS, EPD_DC, EPD_RST, EPD_BUSY));
      drawAndRefresh(display);
      break;
    }
    case 2: {
      GxEPD2_3C<GxEPD2_750c, GxEPD2_750c::HEIGHT> display(
        GxEPD2_750c(EPD_CS, EPD_DC, EPD_RST, EPD_BUSY));
      drawAndRefresh(display);
      break;
    }
    case 3: {
      GxEPD2_3C<GxEPD2_750c_Z90, GxEPD2_750c_Z90::HEIGHT> display(
        GxEPD2_750c_Z90(EPD_CS, EPD_DC, EPD_RST, EPD_BUSY));
      drawAndRefresh(display);
      break;
    }
    case 4: {
      GxEPD2_3C<GxEPD2_583c_Z83, GxEPD2_583c_Z83::HEIGHT> display(
        GxEPD2_583c_Z83(EPD_CS, EPD_DC, EPD_RST, EPD_BUSY));
      drawAndRefresh(display);
      break;
    }
  }
}

// 初始化 + 画测试图案 + 刷屏
// 使用自定义 SPI 引脚
template <typename T>
void drawAndRefresh(T& display) {
  // 初始化自定义 SPI，并通过 init 的 SPI 重载版本传入
  epdSPI.begin(EPD_CLK, EPD_MOSI, -1, EPD_CS);

  display.init(115200, true, 20, false, epdSPI, SPISettings(4000000, MSBFIRST, SPI_MODE0));

  Serial.print("    屏幕尺寸: ");
  Serial.print(display.width());
  Serial.print(" x ");
  Serial.println(display.height());

  display.setFullWindow();
  display.firstPage();
  do {
    display.fillScreen(GxEPD_WHITE);

    // 黑色大边框
    display.drawRect(0, 0, display.width(), display.height(), GxEPD_BLACK);
    display.drawRect(2, 2, display.width() - 4, display.height() - 4, GxEPD_BLACK);

    // 红色填充块（测红色通道）
    int bw = display.width() / 4;
    int bh = display.height() / 4;
    display.fillRect((display.width() - bw) / 2, (display.height() - bh) / 2, bw, bh, GxEPD_RED);

    // 黑色小块（测黑色通道）
    display.fillRect(30, display.height() - 70, 100, 50, GxEPD_BLACK);

    // 文字
    display.setTextColor(GxEPD_BLACK);
    display.setTextSize(2);
    display.setCursor(20, 20);
    display.print("E-PAPER TEST");
    display.setCursor(20, 50);
    display.print("W");
    display.print(display.width());
    display.print(" H");
    display.print(display.height());
  } while (display.nextPage());

  display.hibernate();
}
