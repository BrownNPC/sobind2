// Documentation comments are carried through to every declaration.

/** A point in space. */
typedef struct Point {
    /** Horizontal coordinate. */
    int x;

    /**
     * Vertical coordinate.
     * The origin is at the top-left.
     */
    int y;
} Point;

/** A tagged struct. */
struct Tagged {
    /** The tag name. */
    const char *name;

    /** The tag value. */
    int value;
};

/** An anonymous struct behind a typedef. */
typedef struct {
    /** The stored value. */
    int value;
} Box;

/** A union of numeric views. */
typedef union Number {
    /** Integer view. */
    int i;

    /** Float view. */
    float f;
} Number;

/** Callback invoked on each item. */
typedef int (*item_cb)(void *data, int index);

/** Adds two numbers. */
int add(int a, int b);

/** The global counter. */
extern int counter;

/** A string constant. */
#define GREETING "hello"

/** The answer. */
#define ANSWER 42

/** The set of supported flags. */
enum Flags {
    /** No flags. */
    FLAG_NONE = 0,

    /** The first flag. */
    FLAG_FIRST = 1
};
