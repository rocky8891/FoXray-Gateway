// Keep native labels for accessible names without making their layout a hit area.
export function preventCheckboxLabelActivation(event: MouseEvent) {
  for (const element of event.composedPath()) {
    if (!(element instanceof Element)) continue;
    if (element.matches("input, button, a[href], select, textarea, summary")) return;
    if (!(element instanceof HTMLLabelElement)) continue;
    const control = element.control;
    if (control instanceof HTMLInputElement && control.type === "checkbox") {
      event.preventDefault();
      return;
    }
  }
}
