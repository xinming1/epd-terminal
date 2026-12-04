/*
 * 硬件核对脚本 v1.1
 *
 * 【已实测确认结论】
 *   ① 电量 ADC 引脚 = GPIO0（raw≈3228 → 3.73V，稳定）
 *   ② IO3 按键 = GPIO3（丝印 IO03，按下接 GND，低电平触发，需 INPUT_PULLUP）
 *
 * 本脚本保留供后续复核/查分压电阻用。
 *
 * 用法：
 *   1. 开发板选 "ESP32C3 Dev Module"
 *   2. 上传后打开串口监视器 115200
 *   3. 观察 ADC 扫描：GPIO0 读数稳定在 ~3228 即电量分压引脚
 *   4. 按键：按 IO3，GPIO3 会显示 LOW
 *
 * 注意：GPIO0 因接分压电路，digitalRead 默认就是 LOW（ADC 引脚作数字读的正常现象），
 *       按键检测需结合"按下时电平变化"判断，而非单纯 LOW。
 */

#include <Arduino.h>

// ===== ADC 扫描相关 =====
// ESP32-C3 ADC1 通道 0~4 对应 GPIO0~4
// 已确认：GPIO0 = 电量分压引脚
const int ADC_PINS[] = {0, 1, 2, 3, 4};
const int ADC_PIN_COUNT = 5;

// ===== 按键检测相关 =====
// 已确认：IO3 按键 = GPIO3（按下接 GND）
const int KEY_PINS[] = {3};
const int KEY_PIN_COUNT = 1;

// 记录上一轮按键状态，用于检测"按下"跳变
int lastKeyState[KEY_PIN_COUNT];

void setup() {
  Serial.begin(115200);
  delay(1000);
  Serial.println();
  Serial.println("========== 硬件核对脚本 v1.1 ==========");
  Serial.println("已确认：电量 ADC = GPIO0，IO3 按键 = GPIO3");
  Serial.println();

  // 按键候选引脚：设为输入上拉（按下接 GND 时读到 LOW）
  for (int i = 0; i < KEY_PIN_COUNT; i++) {
    pinMode(KEY_PINS[i], INPUT_PULLUP);
    lastKeyState[i] = digitalRead(KEY_PINS[i]);
  }
  Serial.println("按键 GPIO3 已设为 INPUT_PULLUP");
  Serial.println();
}

void loop() {
  // ===== 第一部分：ADC 扫描 =====
  Serial.println("===== ADC 扫描 =====");
  for (int i = 0; i < ADC_PIN_COUNT; i++) {
    int pin = ADC_PINS[i];
    long sum = 0;
    const int samples = 64;
    for (int s = 0; s < samples; s++) {
      sum += analogRead(pin);
      delayMicroseconds(100);
    }
    int raw = sum / samples;
    float vbat = (raw / 4095.0) * 1.1 * 4.3;

    Serial.print("  GPIO");
    Serial.print(pin);
    Serial.print(": raw=");
    Serial.print(raw);
    Serial.print("  ~Vbat=");
    Serial.print(vbat, 2);
    Serial.print("V");

    if (pin == 0) {
      Serial.println("   <- ★ 电量分压引脚（已确认）");
    } else {
      Serial.println();
    }
  }

  // ===== 第二部分：按键检测（检测跳变，避免 GPIO0 误报）=====
  for (int i = 0; i < KEY_PIN_COUNT; i++) {
    int pin = KEY_PINS[i];
    int state = digitalRead(pin);
    if (state == LOW && lastKeyState[i] == HIGH) {
      Serial.print("  ★★ IO3 按键被按下！(GPIO");
      Serial.print(pin);
      Serial.println(" 从 HIGH -> LOW)");
    } else if (state == HIGH && lastKeyState[i] == LOW) {
      Serial.println("      IO3 按键松开 (LOW -> HIGH)");
    }
    lastKeyState[i] = state;
  }

  delay(500);
}
