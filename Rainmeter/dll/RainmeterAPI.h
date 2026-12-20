// Rainmeter 插件 API 的最小声明 + 运行时解析。
//
// Rainmeter 的 Rm* 函数由 Rainmeter.exe 导出，官方 SDK 通过 Rainmeter.lib 链接。
// 这里不依赖导入库：运行时用 GetProcAddress 从宿主进程解析（插件就运行在 Rainmeter.exe 里），
// 这样不引入额外二进制依赖也能编译。
#pragma once
#include <windows.h>
#include <string>

#ifdef __cplusplus
#define PLUGIN_EXPORT extern "C" __declspec(dllexport)
#else
#define PLUGIN_EXPORT __declspec(dllexport)
#endif

// Rainmeter 测量插件的导出函数（签名固定）：
//   void Initialize(void** data, void* rm)
//   void Reload(void* data, void* rm, double* maxValue)
//   double Update(void* data)
//   LPCWSTR GetString(void* data)
//   void ExecuteBang(void* data, LPCWSTR args)
//   void Finalize(void* data)

enum LOGLEVEL {
  LOG_ERROR = 1,
  LOG_WARNING = 2,
  LOG_NOTICE = 3,
  LOG_DEBUG = 4,
};

namespace rmapi {

using ReadStringFn = LPCWSTR(__stdcall*)(void*, LPCWSTR, LPCWSTR, BOOL);
using ReadIntFn = int(__stdcall*)(void*, LPCWSTR, int);
using LogFn = void(__stdcall*)(void*, int, LPCWSTR);

inline void* Resolve(const char* name) {
  HMODULE host = GetModuleHandleW(nullptr);
  if (!host) return nullptr;
  void* fn = reinterpret_cast<void*>(GetProcAddress(host, name));
#ifdef _M_IX86
  // 32 位宿主里 __stdcall 导出名是装饰过的（如 _RmReadString@16）
  if (!fn) {
    std::string decorated = std::string("_") + name + "@16";
    fn = reinterpret_cast<void*>(GetProcAddress(host, decorated.c_str()));
  }
#else
  (void)name;
#endif
  return fn;
}

inline LPCWSTR ReadString(void* rm, LPCWSTR option, LPCWSTR defValue) {
  static ReadStringFn fn = reinterpret_cast<ReadStringFn>(Resolve("RmReadString"));
  if (!fn) return defValue;
  return fn(rm, option, defValue, FALSE);
}

inline int ReadInt(void* rm, LPCWSTR option, int defValue) {
  static ReadIntFn fn = reinterpret_cast<ReadIntFn>(Resolve("RmReadInt"));
  if (!fn) return defValue;
  return fn(rm, option, defValue);
}

inline void Log(void* rm, int level, LPCWSTR message) {
  static LogFn fn = reinterpret_cast<LogFn>(Resolve("RmLog"));
  if (fn) fn(rm, level, message);
}

}  // namespace rmapi
