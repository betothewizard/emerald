#include "main/network_settings.hpp"
#include <cassert>
#include <string>

using namespace emerald::fw;

int main() {
  NetworkSettings settings{};
  assert(parse_settings("\n\n\n", settings));
  assert(parse_settings("home\n1234567\n\n", settings));
  assert(parse_settings("home\n12345678\n", settings));
  assert(parse_settings("home\n12345678\n\n\n", settings));
  assert(parse_settings(std::string("a\0b", 3) + "\n12345678\n\n", settings));
  assert(parse_settings(std::string(33, 'a') + "\n12345678\n\n", settings));
  assert(parse_settings("net\n" + std::string(64, 'z') + "\n\n", settings));
  assert(!parse_settings(
      std::string(32, 'a') + "\n" + std::string(63, 'b') + "\n\n", settings));
  assert(strlen(settings.ssid) == 32 && strlen(settings.password) == 63);
  assert(!parse_settings("Cà phê & +%\n pass #1! \n\n", settings));
  assert(!parse_settings("\n\nhttps://my-mac.local:8787/\n0123456789abcdef",
                         settings));
  assert(std::string(settings.ssid) == "Cà phê & +%");
  assert(std::string(settings.password) == " pass #1! ");
  assert(std::string(settings.url) == "https://my-mac.local:8787");
  for (const char *url :
       {"http://bad:0", "http://bad:65536", "file:///etc", "http://abc@bad",
        "https://bad/path", "http://", "http://mac?x=1", "http://a:9:80"}) {
    assert(parse_settings(
        std::string("new\n12345678\n") + url + "\n0123456789abcdef", settings));
    assert(std::string(settings.ssid) == "Cà phê & +%");
  }
  assert(parse_settings("\n\nhttp://another.local:8787\n", settings));
  assert(parse_settings("\n\n\n0123456789abcdef", settings));
  assert(!parse_settings("new\n12345678\n\n", settings));
  assert(std::string(settings.token) == "0123456789abcdef");
  assert(std::string(settings.url) == "https://my-mac.local:8787");
}
