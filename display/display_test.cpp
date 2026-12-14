#include "defaults.hpp"

int main() {
  static_assert(emerald::width == 320 && emerald::height == 240);
  static_assert(emerald::default_pet_name == "emerald");
}
