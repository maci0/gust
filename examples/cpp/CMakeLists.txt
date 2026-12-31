cmake_minimum_required(VERSION 3.17)
project(gust_compass_cpp LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

enable_testing()

foreach(dir north east south west)
    add_executable(${dir} src/${dir}.cpp src/compass.cpp)
    add_test(NAME ${dir} COMMAND ${dir})
    set_tests_properties(${dir} PROPERTIES PASS_REGULAR_EXPRESSION "^${dir}\r?\n$")
endforeach()
