cmake_minimum_required(VERSION 3.12)

project(
    ArgParser
    VERSION 1.0
    DESCRIPTION "Command-line argument parser for C++"
    LANGUAGES CXX
)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED True)


add_subdirectory(lib)
add_subdirectory(bin)


enable_testing()
add_subdirectory(tests)



