#include "compass.hpp"

#include <iostream>

namespace compass {
void announce(std::string_view direction) {
    std::cout << direction << '\n';
}
}
