import { createRoot } from "react-dom/client";

import { getSettings } from "../stash.js";
import "./index.css";

// Both pages start from the stored settings.
export async function mount(Page) {
  const settings = await getSettings();
  createRoot(document.getElementById("root")).render(<Page initial={settings} />);
}
