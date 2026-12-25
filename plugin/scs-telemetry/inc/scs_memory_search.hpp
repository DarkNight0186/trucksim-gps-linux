#ifndef SCS_MEMORY_SEARCH_HPP
#define SCS_MEMORY_SEARCH_HPP

#include <cstddef>
#include <cstdint>

const unsigned int RECIPE_MAX_TEXT = 1024;
const unsigned int RECIPE_SYMBOLS = 26;
const unsigned int RECIPE_MAX_PATTERN = 32;
const unsigned int RECIPE_MAX_PATTERN_CAPTURES = 4;
const unsigned int RECIPE_MAX_FIELDS = 4;
const unsigned int RECIPE_MAX_CAPTURES = 8;
const unsigned int RECIPE_MAX_STEPS = 8;
const unsigned int RECIPE_MAX_NAME = 64;
const unsigned int RECIPE_MAX_LOOKBACK = 4096;
const unsigned int RECIPE_MAX_CHILDREN = 1024;
const unsigned int RECIPE_MAX_VOTE_GAP = 64;
const unsigned int RECIPE_MAX_VOTES = 16;

enum recipe_children_t { CHILDREN_ARRAY, CHILDREN_COUNT, CHILDREN_ID, CHILDREN_STEP, CHILDREN_MAX, CHILDREN_FIELDS };

struct recipe_capture_t {
  uint8_t symbol;
  uint8_t offset;
  uint8_t kind;
};

struct recipe_pattern_t {
  uint8_t bytes[RECIPE_MAX_PATTERN];
  uint8_t fixed[RECIPE_MAX_PATTERN];
  uint8_t length;
  uint8_t capture_count;
  recipe_capture_t captures[RECIPE_MAX_PATTERN_CAPTURES];
};

struct recipe_vote_t {
  recipe_pattern_t site;
  recipe_pattern_t load;
  uint32_t within;
  uint32_t below;
};

struct recipe_field_t {
  uint8_t symbol;
  uint8_t name_length;
  char name[RECIPE_MAX_NAME];
  int64_t delta;
};

struct recipe_term_t {
  uint8_t symbol;
  uint64_t constant;
};

struct recipe_chain_t {
  uint8_t count;
  recipe_term_t terms[RECIPE_MAX_STEPS + 1];
};

struct recipe_t {
  uint8_t field_count;
  recipe_field_t fields[RECIPE_MAX_FIELDS];
  recipe_pattern_t anchor;
  uint32_t lookback;
  uint8_t capture_count;
  recipe_pattern_t captures[RECIPE_MAX_CAPTURES];
  bool has_vote;
  recipe_vote_t vote;
  recipe_chain_t value;
  recipe_chain_t node;
  uint32_t children[CHILDREN_FIELDS];
};

struct memory_section_t {
  const uint8_t* data;
  size_t size;
  uint64_t address;
};

struct located_chain_t {
  uint8_t count;
  uint64_t terms[RECIPE_MAX_STEPS + 1];
};

struct recipe_located_t {
  uint64_t symbols[RECIPE_SYMBOLS];
  located_chain_t value;
  located_chain_t node;
  uint32_t children[CHILDREN_FIELDS];
};

enum memory_read_t { MEMORY_READ_OK, MEMORY_READ_NULL, MEMORY_READ_FAULT };

bool recipe_parse(const char* text, size_t length, recipe_t* recipe);
bool recipe_search(const recipe_t& recipe, const memory_section_t& code, const memory_section_t& consts,
                   const memory_section_t& vars, recipe_located_t* located);
bool recipe_locate_module(const void* module, const recipe_t& recipe, recipe_located_t* located);
memory_read_t recipe_read(const recipe_located_t& located, uint32_t* value, uint32_t* count);

#endif
