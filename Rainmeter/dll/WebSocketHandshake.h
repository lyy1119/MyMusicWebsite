#pragma once
#include <cstdint>
#include <string>
#include <cstring>

namespace lyrics {

/* ------------------------------ SHA1 + Base64 ------------------------------ */

struct Sha1 {
  uint32_t h[5] = {0x67452301u, 0xEFCDAB89u, 0x98BADCFEu, 0x10325476u, 0xC3D2E1F0u};

  static uint32_t Rotl(uint32_t v, int bits) { return (v << bits) | (v >> (32 - bits)); }

  void Process(const unsigned char* block) {
    uint32_t w[80];
    for (int i = 0; i < 16; ++i) {
      w[i] = (uint32_t(block[i * 4]) << 24) | (uint32_t(block[i * 4 + 1]) << 16) |
             (uint32_t(block[i * 4 + 2]) << 8) | uint32_t(block[i * 4 + 3]);
    }
    for (int i = 16; i < 80; ++i) {
      w[i] = Rotl(w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16], 1);
    }
    uint32_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4];
    for (int i = 0; i < 80; ++i) {
      uint32_t f, k;
      if (i < 20) { f = (b & c) | ((~b) & d); k = 0x5A827999u; }
      else if (i < 40) { f = b ^ c ^ d; k = 0x6ED9EBA1u; }
      else if (i < 60) { f = (b & c) | (b & d) | (c & d); k = 0x8F1BBCDCu; }
      else { f = b ^ c ^ d; k = 0xCA62C1D6u; }
      uint32_t t = Rotl(a, 5) + f + e + k + w[i];
      e = d; d = c; c = Rotl(b, 30); b = a; a = t;
    }
    h[0] += a; h[1] += b; h[2] += c; h[3] += d; h[4] += e;
  }

  void Update(const std::string& data) {
    std::string buf = data;
    buf.push_back((char)0x80);
    while (buf.size() % 64 != 56) buf.push_back('\0');
    uint64_t bits = uint64_t(data.size()) * 8;
    for (int i = 7; i >= 0; --i) buf.push_back((char)((bits >> (8 * i)) & 0xFF));
    for (size_t i = 0; i + 64 <= buf.size(); i += 64) {
      Process(reinterpret_cast<const unsigned char*>(&buf[i]));
    }
  }

  std::string Digest() const {
    std::string out;
    out.resize(20);
    for (int i = 0; i < 5; ++i) {
      out[i * 4] = (char)((h[i] >> 24) & 0xFF);
      out[i * 4 + 1] = (char)((h[i] >> 16) & 0xFF);
      out[i * 4 + 2] = (char)((h[i] >> 8) & 0xFF);
      out[i * 4 + 3] = (char)(h[i] & 0xFF);
    }
    return out;
  }
};

inline std::string Base64(const std::string& in) {
  static const char* table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  std::string out;
  size_t i = 0;
  while (i + 2 < in.size()) {
    unsigned int n = (unsigned char)in[i] << 16 | (unsigned char)in[i + 1] << 8 | (unsigned char)in[i + 2];
    out.push_back(table[(n >> 18) & 63]);
    out.push_back(table[(n >> 12) & 63]);
    out.push_back(table[(n >> 6) & 63]);
    out.push_back(table[n & 63]);
    i += 3;
  }
  if (i + 1 == in.size()) {
    unsigned int n = (unsigned char)in[i] << 16;
    out.push_back(table[(n >> 18) & 63]);
    out.push_back(table[(n >> 12) & 63]);
    out.push_back('=');
    out.push_back('=');
  } else if (i + 2 == in.size()) {
    unsigned int n = (unsigned char)in[i] << 16 | (unsigned char)in[i + 1] << 8;
    out.push_back(table[(n >> 18) & 63]);
    out.push_back(table[(n >> 12) & 63]);
    out.push_back(table[(n >> 6) & 63]);
    out.push_back('=');
  }
  return out;
}


}  // namespace lyrics
