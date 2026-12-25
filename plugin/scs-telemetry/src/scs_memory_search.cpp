#include "scs_memory_search.hpp"

#include <windows.h>

#include <cstring>

namespace {

const uint8_t CONSTANT = RECIPE_SYMBOLS;
enum capture_kind_t { KIND_U8 = 1, KIND_U32, KIND_REL32 };

struct line_t {
  const char* p;
  const char* end;
};

bool is_space(char c) { return c == ' ' || c == '\t' || c == '\r'; }

bool next_token(line_t& line, const char*& token, size_t& length) {
  while (line.p < line.end && is_space(*line.p)) ++line.p;
  if (line.p == line.end) return false;
  token = line.p;
  while (line.p < line.end && !is_space(*line.p)) ++line.p;
  length = line.p - token;
  return true;
}

bool token_is(const char* token, size_t length, const char* word) {
  return strlen(word) == length && memcmp(token, word, length) == 0;
}

int hex_digit(char c) {
  if (c >= '0' && c <= '9') return c - '0';
  if (c >= 'A' && c <= 'F') return c - 'A' + 10;
  if (c >= 'a' && c <= 'f') return c - 'a' + 10;
  return -1;
}

bool parse_number(const char* token, size_t length, int64_t* out) {
  bool negative = false;
  if (length > 0 && (token[0] == '+' || token[0] == '-')) {
    negative = token[0] == '-';
    ++token;
    --length;
  }
  uint64_t value = 0;
  if (length > 2 && token[0] == '0' && (token[1] == 'x' || token[1] == 'X')) {
    if (length - 2 > 15) return false;
    for (size_t i = 2; i < length; ++i) {
      int digit = hex_digit(token[i]);
      if (digit < 0) return false;
      value = value * 16 + digit;
    }
  } else {
    if (length == 0 || length > 18) return false;
    for (size_t i = 0; i < length; ++i) {
      if (token[i] < '0' || token[i] > '9') return false;
      value = value * 10 + (token[i] - '0');
    }
  }
  *out = negative ? -static_cast<int64_t>(value) : static_cast<int64_t>(value);
  return true;
}

bool parse_unsigned(const char* token, size_t length, uint32_t limit, uint32_t* out) {
  int64_t value;
  if (!parse_number(token, length, &value) || value < 0 || value > limit) return false;
  *out = static_cast<uint32_t>(value);
  return true;
}

bool parse_symbol(const char* token, size_t length, uint8_t* out) {
  if (length != 1 || token[0] < 'A' || token[0] > 'Z') return false;
  *out = static_cast<uint8_t>(token[0] - 'A');
  return true;
}

bool parse_capture(const char* token, size_t length, recipe_capture_t* capture, uint8_t* size) {
  if (length < 5 || token[0] != '{' || token[length - 1] != '}' || token[2] != ':') return false;
  if (!parse_symbol(token + 1, 1, &capture->symbol)) return false;
  const char* kind = token + 3;
  size_t kind_length = length - 4;
  if (token_is(kind, kind_length, "u8")) {
    capture->kind = KIND_U8;
    *size = 1;
  } else if (token_is(kind, kind_length, "u32")) {
    capture->kind = KIND_U32;
    *size = 4;
  } else if (token_is(kind, kind_length, "rel32")) {
    capture->kind = KIND_REL32;
    *size = 4;
  } else {
    return false;
  }
  return true;
}

bool parse_pattern(line_t& line, recipe_pattern_t* pattern) {
  memset(pattern, 0, sizeof(*pattern));
  bool any_fixed = false;
  const char* token;
  size_t length;
  while (next_token(line, token, length)) {
    if (token[0] == '{') {
      recipe_capture_t capture;
      uint8_t size;
      if (!parse_capture(token, length, &capture, &size)) return false;
      if (pattern->capture_count == RECIPE_MAX_PATTERN_CAPTURES || pattern->length + size > RECIPE_MAX_PATTERN) return false;
      for (uint8_t i = 0; i < pattern->capture_count; ++i) {
        if (pattern->captures[i].symbol == capture.symbol) return false;
      }
      capture.offset = pattern->length;
      pattern->captures[pattern->capture_count++] = capture;
      pattern->length += size;
      continue;
    }
    if (length != 2 || pattern->length == RECIPE_MAX_PATTERN) return false;
    if (token[0] == '?' && token[1] == '?') {
      pattern->length++;
      continue;
    }
    int high = hex_digit(token[0]);
    int low = hex_digit(token[1]);
    if (high < 0 || low < 0) return false;
    pattern->bytes[pattern->length] = static_cast<uint8_t>(high * 16 + low);
    pattern->fixed[pattern->length] = 1;
    pattern->length++;
    any_fixed = true;
  }
  return any_fixed;
}

bool parse_vote(line_t& line, recipe_vote_t* vote) {
  const char* token;
  size_t length;
  if (!next_token(line, token, length) || !parse_unsigned(token, length, RECIPE_MAX_VOTE_GAP, &vote->within)) return false;
  if (!next_token(line, token, length) || !parse_unsigned(token, length, 0xFFFFFFFFu, &vote->below)) return false;
  const char* slash = static_cast<const char*>(memchr(line.p, '/', line.end - line.p));
  if (slash == nullptr) return false;
  line_t site = {line.p, slash};
  line_t load = {slash + 1, line.end};
  return parse_pattern(site, &vote->site) && parse_pattern(load, &vote->load) && vote->load.capture_count == 1 &&
         vote->load.captures[0].kind != KIND_REL32;
}

bool parse_chain(line_t& line, recipe_chain_t* chain) {
  memset(chain, 0, sizeof(*chain));
  const char* token;
  size_t length;
  while (next_token(line, token, length)) {
    if (chain->count == RECIPE_MAX_STEPS + 1) return false;
    if (token[0] == '+') {
      ++token;
      --length;
    }
    recipe_term_t& term = chain->terms[chain->count++];
    if (parse_symbol(token, length, &term.symbol)) continue;
    int64_t value;
    if (!parse_number(token, length, &value) || value < 0) return false;
    term.symbol = CONSTANT;
    term.constant = static_cast<uint64_t>(value);
  }
  return chain->count >= 2 && chain->terms[0].symbol != CONSTANT;
}

bool parse_field(line_t& line, recipe_field_t* field) {
  memset(field, 0, sizeof(*field));
  field->delta = -24;
  const char* token;
  size_t length;
  if (!next_token(line, token, length) || !parse_symbol(token, length, &field->symbol)) return false;
  if (!next_token(line, token, length) || length >= RECIPE_MAX_NAME) return false;
  for (size_t i = 0; i < length; ++i) {
    char c = token[i];
    bool valid = (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '.';
    if (!valid) return false;
  }
  memcpy(field->name, token, length);
  field->name_length = static_cast<uint8_t>(length);
  if (next_token(line, token, length)) {
    if (!parse_number(token, length, &field->delta) || field->delta < -4096 || field->delta > 4096) return false;
  }
  return !next_token(line, token, length);
}

bool bind_pattern(const recipe_pattern_t& pattern, uint32_t* bound) {
  uint32_t added = 0;
  for (uint8_t i = 0; i < pattern.capture_count; ++i) {
    uint32_t bit = 1u << pattern.captures[i].symbol;
    if (*bound & bit) {
      if (pattern.captures[i].kind == KIND_REL32) return false;
    } else {
      added |= bit;
    }
  }
  *bound |= added;
  return true;
}

bool chain_bound(const recipe_chain_t& chain, uint32_t bound) {
  for (uint8_t i = 0; i < chain.count; ++i) {
    if (chain.terms[i].symbol != CONSTANT && !(bound & (1u << chain.terms[i].symbol))) return false;
  }
  return true;
}

bool validate(const recipe_t& recipe) {
  uint32_t bound = 0;
  for (uint8_t i = 0; i < recipe.field_count; ++i) {
    uint32_t bit = 1u << recipe.fields[i].symbol;
    if (bound & bit) return false;
    bound |= bit;
  }
  if (!bind_pattern(recipe.anchor, &bound)) return false;
  for (uint8_t i = 0; i < recipe.capture_count; ++i) {
    if (!bind_pattern(recipe.captures[i], &bound)) return false;
  }
  if (recipe.capture_count > 0 && recipe.lookback == 0) return false;
  if (recipe.has_vote) {
    const recipe_pattern_t& site = recipe.vote.site;
    for (uint8_t i = 0; i < site.capture_count; ++i) {
      if (!(bound & (1u << site.captures[i].symbol)) || site.captures[i].kind == KIND_REL32) return false;
    }
    uint32_t bit = 1u << recipe.vote.load.captures[0].symbol;
    if (bound & bit) return false;
    bound |= bit;
  }
  const uint32_t* children = recipe.children;
  if (children[CHILDREN_STEP] == 0 || children[CHILDREN_MAX] == 0 || children[CHILDREN_MAX] > 64) return false;
  if (static_cast<uint64_t>(children[CHILDREN_STEP]) * children[CHILDREN_MAX] > 0xFFFFFFFFull) return false;
  return chain_bound(recipe.value, bound) && chain_bound(recipe.node, bound);
}

size_t find_bytes(const uint8_t* data, size_t size, const uint8_t* needle, size_t length, size_t from) {
  size_t key = 0;
  while (key < length && needle[key] == 0) ++key;
  if (key == length) key = 0;
  for (size_t i = from + key; i + length <= size + key;) {
    const void* hit = memchr(data + i, needle[key], size - i);
    if (hit == nullptr) return SIZE_MAX;
    size_t start = static_cast<const uint8_t*>(hit) - data - key;
    if (start + length > size) return SIZE_MAX;
    if (memcmp(data + start, needle, length) == 0) return start;
    i = start + key + 1;
  }
  return SIZE_MAX;
}

bool find_field(const recipe_field_t& field, const memory_section_t& consts, const memory_section_t& vars,
                uint64_t* value) {
  uint8_t needle[RECIPE_MAX_NAME + 2] = {};
  memcpy(needle + 1, field.name, field.name_length);
  size_t needle_length = field.name_length + 2u;
  for (size_t at = find_bytes(consts.data, consts.size, needle, needle_length, 0); at != SIZE_MAX;
       at = find_bytes(consts.data, consts.size, needle, needle_length, at + 1)) {
    uint64_t pointer = consts.address + at + 1;
    for (size_t j = 0; j + 8 <= vars.size; j += 8) {
      uint64_t candidate;
      memcpy(&candidate, vars.data + j, 8);
      if (candidate != pointer) continue;
      int64_t source = static_cast<int64_t>(j) + field.delta;
      if (source < 0 || static_cast<uint64_t>(source) + 8 > vars.size) continue;
      memcpy(value, vars.data + source, 8);
      return true;
    }
  }
  return false;
}

bool fill_pattern(const recipe_pattern_t& pattern, const uint64_t* symbols, uint32_t defined, recipe_pattern_t* out) {
  *out = pattern;
  for (uint8_t i = 0; i < pattern.capture_count; ++i) {
    const recipe_capture_t& capture = pattern.captures[i];
    if (!(defined & (1u << capture.symbol))) continue;
    uint64_t value = symbols[capture.symbol];
    uint8_t size = capture.kind == KIND_U8 ? 1 : 4;
    if (size == 1 ? value > 0xFF : value > 0xFFFFFFFFull) return false;
    for (uint8_t b = 0; b < size; ++b) {
      out->bytes[capture.offset + b] = static_cast<uint8_t>(value >> (8 * b));
      out->fixed[capture.offset + b] = 1;
    }
  }
  return true;
}

bool matches(const uint8_t* at, const recipe_pattern_t& pattern) {
  for (uint8_t i = 0; i < pattern.length; ++i) {
    if (pattern.fixed[i] && at[i] != pattern.bytes[i]) return false;
  }
  return true;
}

void longest_fixed_run(const recipe_pattern_t& pattern, uint8_t* start, uint8_t* length) {
  *start = 0;
  *length = 0;
  for (uint8_t i = 0; i < pattern.length;) {
    if (!pattern.fixed[i]) {
      ++i;
      continue;
    }
    uint8_t j = i;
    while (j < pattern.length && pattern.fixed[j]) ++j;
    if (j - i > *length) {
      *start = i;
      *length = j - i;
    }
    i = j;
  }
}

size_t find_unique(const memory_section_t& code, const recipe_pattern_t& pattern) {
  uint8_t run_start, run_length;
  longest_fixed_run(pattern, &run_start, &run_length);
  size_t found = SIZE_MAX;
  for (size_t at = find_bytes(code.data, code.size, pattern.bytes + run_start, run_length, run_start); at != SIZE_MAX;
       at = find_bytes(code.data, code.size, pattern.bytes + run_start, run_length, at + 1)) {
    size_t start = at - run_start;
    if (start + pattern.length > code.size || !matches(code.data + start, pattern)) continue;
    if (found != SIZE_MAX) return SIZE_MAX;
    found = start;
  }
  return found;
}

size_t find_last_before(const memory_section_t& code, const recipe_pattern_t& pattern, size_t end, uint32_t lookback) {
  size_t first = end > lookback ? end - lookback : 0;
  for (size_t start = end; start-- > first;) {
    if (start + pattern.length <= end && matches(code.data + start, pattern)) return start;
  }
  return SIZE_MAX;
}

void read_captures(const memory_section_t& code, const recipe_pattern_t& pattern, size_t at, uint64_t* symbols,
                   uint32_t* defined) {
  uint32_t added = 0;
  for (uint8_t i = 0; i < pattern.capture_count; ++i) {
    const recipe_capture_t& capture = pattern.captures[i];
    if (*defined & (1u << capture.symbol)) continue;
    const uint8_t* bytes = code.data + at + capture.offset;
    uint64_t value;
    if (capture.kind == KIND_U8) {
      value = bytes[0];
    } else {
      uint32_t raw;
      memcpy(&raw, bytes, 4);
      value = capture.kind == KIND_U32 ? raw
                                       : code.address + at + pattern.length + static_cast<int64_t>(static_cast<int32_t>(raw));
    }
    symbols[capture.symbol] = value;
    added |= 1u << capture.symbol;
  }
  *defined |= added;
}

bool search_pattern(const memory_section_t& code, const recipe_pattern_t& pattern, size_t* at, uint64_t* symbols,
                    uint32_t* defined, size_t end, uint32_t lookback) {
  recipe_pattern_t filled;
  if (!fill_pattern(pattern, symbols, *defined, &filled)) return false;
  *at = lookback == 0 ? find_unique(code, filled) : find_last_before(code, filled, end, lookback);
  if (*at == SIZE_MAX) return false;
  read_captures(code, filled, *at, symbols, defined);
  return true;
}

bool count_votes(const memory_section_t& code, const recipe_vote_t& vote, const uint64_t* symbols, uint32_t defined,
                 uint64_t* winner) {
  recipe_pattern_t site;
  if (!fill_pattern(vote.site, symbols, defined, &site)) return false;
  const recipe_pattern_t& load = vote.load;
  const recipe_capture_t& capture = load.captures[0];
  uint32_t values[RECIPE_MAX_VOTES], counts[RECIPE_MAX_VOTES];
  unsigned int used = 0;
  uint8_t run_start, run_length;
  longest_fixed_run(site, &run_start, &run_length);
  for (size_t at = find_bytes(code.data, code.size, site.bytes + run_start, run_length, run_start); at != SIZE_MAX;
       at = find_bytes(code.data, code.size, site.bytes + run_start, run_length, at + 1)) {
    size_t end = at - run_start + site.length;
    if (end > code.size || !matches(code.data + end - site.length, site)) continue;
    for (uint32_t gap = 0; gap <= vote.within && end + gap + load.length <= code.size; ++gap) {
      const uint8_t* candidate = code.data + end + gap;
      if (!matches(candidate, load)) continue;
      uint32_t value = candidate[capture.offset];
      if (capture.kind == KIND_U32) memcpy(&value, candidate + capture.offset, 4);
      if (value >= vote.below) continue;
      unsigned int i = 0;
      while (i < used && values[i] != value) ++i;
      if (i == used && used < RECIPE_MAX_VOTES) {
        values[used] = value;
        counts[used++] = 0;
      }
      if (i < used) ++counts[i];
      break;
    }
  }
  unsigned int best = 0, best_count = 0;
  bool tie = false;
  for (unsigned int i = 0; i < used; ++i) {
    if (counts[i] > best_count) {
      best = i;
      best_count = counts[i];
      tie = false;
    } else if (counts[i] == best_count) {
      tie = true;
    }
  }
  if (best_count == 0 || tie) return false;
  *winner = values[best];
  return true;
}

void resolve_chain(const recipe_chain_t& chain, const uint64_t* symbols, located_chain_t* out) {
  out->count = chain.count;
  for (uint8_t i = 0; i < chain.count; ++i) {
    const recipe_term_t& term = chain.terms[i];
    out->terms[i] = term.symbol == CONSTANT ? term.constant : symbols[term.symbol];
  }
}

#ifdef _WIN64
const DWORD readable_protection = PAGE_READONLY | PAGE_READWRITE | PAGE_WRITECOPY | PAGE_EXECUTE_READ |
                                  PAGE_EXECUTE_READWRITE | PAGE_EXECUTE_WRITECOPY;

bool range_readable(uint64_t begin, uint64_t end) {
  while (begin < end) {
    MEMORY_BASIC_INFORMATION info;
    if (VirtualQuery(reinterpret_cast<const void*>(begin), &info, sizeof(info)) == 0) return false;
    if (info.State != MEM_COMMIT || !(info.Protect & readable_protection) || (info.Protect & PAGE_GUARD)) return false;
    begin = reinterpret_cast<uint64_t>(info.BaseAddress) + info.RegionSize;
  }
  return true;
}

bool module_section(const uint8_t* base, const IMAGE_NT_HEADERS* headers, const char* name, memory_section_t* out) {
  const IMAGE_SECTION_HEADER* section = IMAGE_FIRST_SECTION(headers);
  for (WORD i = 0; i < headers->FileHeader.NumberOfSections; ++i, ++section) {
    if (strncmp(reinterpret_cast<const char*>(section->Name), name, IMAGE_SIZEOF_SHORT_NAME) != 0) continue;
    out->data = base + section->VirtualAddress;
    out->size = section->Misc.VirtualSize;
    out->address = reinterpret_cast<uint64_t>(out->data);
    return range_readable(out->address, out->address + out->size);
  }
  return false;
}

bool locate_module(const uint8_t* base, const recipe_t& recipe, recipe_located_t* located) {
  if (!range_readable(reinterpret_cast<uint64_t>(base), reinterpret_cast<uint64_t>(base) + sizeof(IMAGE_DOS_HEADER))) return false;
  const auto* dos = reinterpret_cast<const IMAGE_DOS_HEADER*>(base);
  if (dos->e_magic != IMAGE_DOS_SIGNATURE) return false;
  const auto* headers = reinterpret_cast<const IMAGE_NT_HEADERS*>(base + dos->e_lfanew);
  if (headers->Signature != IMAGE_NT_SIGNATURE) return false;
  memory_section_t code, consts, vars;
  return module_section(base, headers, ".text", &code) && module_section(base, headers, ".rdata", &consts) &&
         module_section(base, headers, ".data", &vars) && recipe_search(recipe, code, consts, vars, located);
}

const unsigned int cache_size = 8;

struct region_cache_t {
  uint64_t begin[cache_size];
  uint64_t end[cache_size];
  unsigned int used;
};

bool readable(region_cache_t& cache, uint64_t address, uint64_t size) {
  if (address > 0x00007FFFFFFFFFFFull) return false;
  for (unsigned int i = 0; i < cache.used; ++i) {
    if (address >= cache.begin[i] && address + size <= cache.end[i]) return true;
  }
  MEMORY_BASIC_INFORMATION info;
  if (VirtualQuery(reinterpret_cast<const void*>(address), &info, sizeof(info)) == 0) return false;
  if (info.State != MEM_COMMIT || !(info.Protect & readable_protection) || (info.Protect & PAGE_GUARD)) return false;
  uint64_t begin = reinterpret_cast<uint64_t>(info.BaseAddress);
  uint64_t end = begin + info.RegionSize;
  if (address + size > end) return false;
  unsigned int slot = cache.used < cache_size ? cache.used++ : static_cast<unsigned int>(address >> 12) % cache_size;
  cache.begin[slot] = begin;
  cache.end[slot] = end;
  return true;
}

bool read_u64(region_cache_t& cache, uint64_t address, uint64_t* out) {
  if (!readable(cache, address, 8)) return false;
  *out = *reinterpret_cast<const volatile uint64_t*>(address);
  return true;
}

bool read_u32(region_cache_t& cache, uint64_t address, uint32_t* out) {
  if (!readable(cache, address, 4)) return false;
  *out = *reinterpret_cast<const volatile uint32_t*>(address);
  return true;
}

memory_read_t follow(region_cache_t& cache, const located_chain_t& chain, uint64_t* leaf) {
  uint64_t address = chain.terms[0];
  for (uint8_t i = 1; i < chain.count; ++i) {
    uint64_t pointer;
    if (!read_u64(cache, address, &pointer)) return MEMORY_READ_FAULT;
    if (pointer == 0) return MEMORY_READ_NULL;
    address = pointer + chain.terms[i];
  }
  *leaf = address;
  return MEMORY_READ_OK;
}

memory_read_t read_count(region_cache_t& cache, const recipe_located_t& located, uint32_t* count) {
  *count = 0;
  uint64_t leaf, node, array;
  uint32_t children;
  memory_read_t result = follow(cache, located.node, &leaf);
  if (result == MEMORY_READ_NULL) return MEMORY_READ_OK;
  if (result != MEMORY_READ_OK || !read_u64(cache, leaf, &node)) return MEMORY_READ_FAULT;
  if (node == 0) return MEMORY_READ_OK;
  const uint32_t* layout = located.children;
  if (!read_u64(cache, node + layout[CHILDREN_ARRAY], &array) || !read_u32(cache, node + layout[CHILDREN_COUNT], &children))
    return MEMORY_READ_FAULT;
  if (children > RECIPE_MAX_CHILDREN) return MEMORY_READ_FAULT;
  uint64_t last = static_cast<uint64_t>(layout[CHILDREN_STEP]) * layout[CHILDREN_MAX];
  for (uint32_t k = 0; k < children; ++k) {
    uint64_t child;
    uint32_t id;
    if (!read_u64(cache, array + 8ull * k, &child)) return MEMORY_READ_FAULT;
    if (child == 0) continue;
    if (!read_u32(cache, child + layout[CHILDREN_ID], &id)) return MEMORY_READ_FAULT;
    if (id >= layout[CHILDREN_STEP] && id <= last && id % layout[CHILDREN_STEP] == 0) ++*count;
  }
  return MEMORY_READ_OK;
}

memory_read_t read_state(const recipe_located_t& located, uint32_t* value, uint32_t* count) {
  region_cache_t cache;
  cache.used = 0;
  uint64_t leaf;
  memory_read_t result = follow(cache, located.value, &leaf);
  if (result != MEMORY_READ_OK) return result;
  if (!read_u32(cache, leaf, value)) return MEMORY_READ_FAULT;
  return read_count(cache, located, count);
}
#endif

}  // namespace

bool recipe_parse(const char* text, size_t length, recipe_t* recipe) {
  if (length == 0 || length > RECIPE_MAX_TEXT) return false;
  memset(recipe, 0, sizeof(*recipe));
  bool anchor = false, lookback = false, value = false, node = false, children = false;
  const char* end = text + length;
  for (const char* p = text; p < end;) {
    const char* line_end = static_cast<const char*>(memchr(p, '\n', end - p));
    if (line_end == nullptr) line_end = end;
    line_t line = {p, line_end};
    p = line_end < end ? line_end + 1 : end;
    if (memchr(line.p, '\0', line.end - line.p) != nullptr) return false;
    const char* token;
    size_t token_length;
    if (!next_token(line, token, token_length)) continue;
    if (token_is(token, token_length, "field")) {
      if (recipe->field_count == RECIPE_MAX_FIELDS || !parse_field(line, &recipe->fields[recipe->field_count++])) return false;
    } else if (token_is(token, token_length, "anchor")) {
      if (anchor || !parse_pattern(line, &recipe->anchor)) return false;
      anchor = true;
    } else if (token_is(token, token_length, "capture")) {
      if (recipe->capture_count == RECIPE_MAX_CAPTURES || !parse_pattern(line, &recipe->captures[recipe->capture_count++]))
        return false;
    } else if (token_is(token, token_length, "lookback")) {
      if (lookback || !next_token(line, token, token_length) ||
          !parse_unsigned(token, token_length, RECIPE_MAX_LOOKBACK, &recipe->lookback) || next_token(line, token, token_length))
        return false;
      lookback = true;
    } else if (token_is(token, token_length, "vote")) {
      if (recipe->has_vote || !parse_vote(line, &recipe->vote)) return false;
      recipe->has_vote = true;
    } else if (token_is(token, token_length, "value")) {
      if (value || !parse_chain(line, &recipe->value)) return false;
      value = true;
    } else if (token_is(token, token_length, "node")) {
      if (node || !parse_chain(line, &recipe->node)) return false;
      node = true;
    } else if (token_is(token, token_length, "children")) {
      if (children) return false;
      for (unsigned int i = 0; i < CHILDREN_FIELDS; ++i) {
        if (!next_token(line, token, token_length) || !parse_unsigned(token, token_length, 0xFFFFFFFFu, &recipe->children[i]))
          return false;
      }
      if (next_token(line, token, token_length)) return false;
      children = true;
    } else {
      return false;
    }
  }
  return anchor && value && node && children && validate(*recipe);
}

bool recipe_search(const recipe_t& recipe, const memory_section_t& code, const memory_section_t& consts,
                   const memory_section_t& vars, recipe_located_t* located) {
  memset(located, 0, sizeof(*located));
  uint64_t* symbols = located->symbols;
  uint32_t defined = 0;
  for (uint8_t i = 0; i < recipe.field_count; ++i) {
    const recipe_field_t& field = recipe.fields[i];
    if (!find_field(field, consts, vars, &symbols[field.symbol])) return false;
    defined |= 1u << field.symbol;
  }
  size_t anchor;
  if (!search_pattern(code, recipe.anchor, &anchor, symbols, &defined, 0, 0)) return false;
  for (uint8_t i = 0; i < recipe.capture_count; ++i) {
    size_t at;
    if (!search_pattern(code, recipe.captures[i], &at, symbols, &defined, anchor, recipe.lookback)) return false;
  }
  if (recipe.has_vote) {
    uint8_t symbol = recipe.vote.load.captures[0].symbol;
    if (count_votes(code, recipe.vote, symbols, defined, &symbols[symbol])) defined |= 1u << symbol;
  }
  if (!chain_bound(recipe.value, defined) || !chain_bound(recipe.node, defined)) return false;
  resolve_chain(recipe.value, symbols, &located->value);
  resolve_chain(recipe.node, symbols, &located->node);
  memcpy(located->children, recipe.children, sizeof(located->children));
  return true;
}

bool recipe_locate_module(const void* module, const recipe_t& recipe, recipe_located_t* located) {
#ifdef _WIN64
  __try {
    return locate_module(static_cast<const uint8_t*>(module), recipe, located);
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return false;
  }
#else
  return false;
#endif
}

memory_read_t recipe_read(const recipe_located_t& located, uint32_t* value, uint32_t* count) {
#ifdef _WIN64
  __try {
    return read_state(located, value, count);
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return MEMORY_READ_FAULT;
  }
#else
  return MEMORY_READ_FAULT;
#endif
}
