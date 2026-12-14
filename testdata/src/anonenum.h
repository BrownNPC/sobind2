/* Anonymous enums should not produce a named type declaration. */
enum {
  MU_KEY_SHIFT     = (1 << 0),
  MU_KEY_CTRL      = (1 << 1),
  MU_KEY_ALT       = (1 << 2),
  MU_KEY_BACKSPACE = (1 << 3),
  MU_KEY_RETURN    = (1 << 4)
};

/* A typedef over an anonymous enum names the type. */
typedef enum {
  TE_A = 0,
  TE_B = 1
} TypedefEnum;

/* A named enum still produces a type declaration. */
enum NamedEnum {
  NAMED_A = 10,
  NAMED_B = 20
};
