#pragma once

#include "scene.hpp"
#include "usage_json.hpp"
#include <arpa/inet.h>
#include <cstdlib>
#include <netdb.h>
#include <string>
#include <sys/socket.h>
#include <sys/time.h>
#include <unistd.h>

namespace emerald {
namespace sim {

using emerald::parse_bundle_json;

inline bool parse_host_port(const std::string &addr, std::string &host,
                            int &port) {
  std::string trimmed = addr;
  if (trimmed.rfind("http://", 0) == 0)
    trimmed = trimmed.substr(7);
  auto slash = trimmed.find('/');
  if (slash != std::string::npos)
    trimmed = trimmed.substr(0, slash);
  auto colon = trimmed.rfind(':');
  if (colon == std::string::npos)
    return false;
  host = trimmed.substr(0, colon);
  if (host.empty())
    return false;
  port = std::atoi(trimmed.substr(colon + 1).c_str());
  return port > 0 && port <= 65535;
}

inline bool http_request_loopback(const std::string &host, int port,
                                  const std::string &method,
                                  const std::string &path, int timeout_sec,
                                  std::string &body_out) {
  struct addrinfo hints {};
  hints.ai_family = AF_INET;
  hints.ai_socktype = SOCK_STREAM;
  struct addrinfo *res = nullptr;
  std::string port_str = std::to_string(port);
  if (getaddrinfo(host.c_str(), port_str.c_str(), &hints, &res) != 0 || !res) {
    return false;
  }

  int fd = socket(res->ai_family, res->ai_socktype, res->ai_protocol);
  if (fd < 0) {
    freeaddrinfo(res);
    return false;
  }

  timeval tv{};
  tv.tv_sec = timeout_sec;
  setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
  setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));

  bool ok = connect(fd, res->ai_addr, res->ai_addrlen) == 0;
  freeaddrinfo(res);
  if (!ok) {
    close(fd);
    return false;
  }

  std::string req = method + " " + path + " HTTP/1.1\r\nHost: " + host + ":" +
                    port_str +
                    "\r\nConnection: close\r\nContent-Length: 0\r\n\r\n";
  size_t sent = 0;
  while (sent < req.size()) {
    ssize_t n = send(fd, req.data() + sent, req.size() - sent, 0);
    if (n <= 0) {
      close(fd);
      return false;
    }
    sent += static_cast<size_t>(n);
  }

  constexpr size_t max_resp = 256 * 1024;
  std::string resp;
  char buf[4096];
  for (;;) {
    ssize_t n = recv(fd, buf, sizeof(buf), 0);
    if (n <= 0)
      break;
    if (resp.size() + static_cast<size_t>(n) > max_resp) {
      close(fd);
      return false;
    }
    resp.append(buf, static_cast<size_t>(n));
  }
  close(fd);

  auto sep = resp.find("\r\n\r\n");
  if (sep == std::string::npos)
    return false;
  std::string header = resp.substr(0, sep);
  if (header.find(" 200 ") == std::string::npos)
    return false;
  body_out = resp.substr(sep + 4);
  return true;
}

} // namespace sim
} // namespace emerald
