// The theme's colours for a verdict, a bench mark or a match chip.
const good = "border-transparent bg-success text-background";
const middling = "border-transparent bg-warning text-background";
const bad = "border-transparent bg-destructive text-destructive-foreground";
const faint = "border-border bg-muted text-muted-foreground";

export const VERDICT_CLASS = { very_likely: good, maybe: middling, weak: faint };
export const MARK_CLASS = { pass: good, close: middling, miss: bad };
export const OVERALL_CLASS = { very_likely: "text-success", maybe: "text-warning" };
export const CHIP_CLASS = {
  good: "border-success/50 text-success",
  partial: "border-warning/50 text-warning",
  miss: "text-muted-foreground line-through",
};
// a panel card's match row (view.js pips)
export const PIP_CLASS = {
  good: "bg-success/20 text-success",
  partial: "bg-warning/20 text-warning",
  bad: "bg-destructive/20 text-destructive",
  unknown: "bg-white/6 text-muted-foreground",
};
