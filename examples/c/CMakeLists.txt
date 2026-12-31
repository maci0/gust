cmake_minimum_required(VERSION 3.17)
project(gust_compass_c LANGUAGES C)

enable_testing()

foreach(dir north east south west)
    add_executable(${dir} src/${dir}.c src/compass.c)
    add_test(NAME ${dir} COMMAND ${dir})
    set_tests_properties(${dir} PROPERTIES PASS_REGULAR_EXPRESSION "^${dir}\r?\n$")
endforeach()
