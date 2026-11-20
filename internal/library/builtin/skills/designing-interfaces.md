---
name: designing-interfaces
description: Use when building or changing anything people see and use: pages, components, forms, dashboards, emails, landing pages. Designs deliberately from the subject and the existing design system, avoids the generic look of generated interfaces, and meets accessibility and responsiveness as a floor.
---

# Designing interfaces

Good interface work starts from what the product is and who uses it, not from a template.

## Before code

1. **Use what exists.** If the project has a design system, tokens or components, use them. Read them first. New patterns only when nothing fits, and then in the same style.
2. **Understand the job.** Who uses this screen, for what, how often, on which device? What is the one thing it must make easy?
3. **Plan the look in a few lines**: colors as tokens, type scale, spacing, the layout as a rough sketch in text. Check it against the job before writing code.

## While building

- Hierarchy first: one clear primary action per view, secondary things quieter.
- Be distinctive in one place, calm everywhere else.
- Write the words: labels and messages say what happens in plain language. Errors say what went wrong and what to do.
- Every state: empty, loading, error, long content, many items, no permission.

## Avoid the generated look

Generic results come from defaults, and the defaults of generated interfaces are easy to spot. Over-used right now:
- a cream or off-white page with a serif headline and a terracotta, rust or brown accent,
- near-black with a single neon or acid accent color,
- newspaper styling: thin rules, small caps, columns, for things that are not editorial,
- the SaaS kit: gradient or glowing hero, rounded cards in a three-column grid, cards inside cards,
- small uppercase labels above every heading, separators made of middle dots, arrows appended to every link,
- emoji as icons, icons in tinted circles, filler copy.

None of these is wrong in itself. Use one only when the subject calls for it, and say why; otherwise derive colors, type and layout from the product, its audience and its content.

## The floor (always)

- WCAG 2.2 AA: text contrast at least 4.5:1, visible focus that is not hidden behind other elements, everything usable with the keyboard, targets at least 24 by 24 px, labels on every control, no information by color alone, alternatives to dragging.
- Respect `prefers-reduced-motion` and `prefers-color-scheme` where the product supports themes.
- Responsive from small phones to wide screens; no horizontal scrolling of the page.
- Do not block paste, zoom or the browser's back button.

## Check your work

Look at the result, do not imagine it: use the verifying-ui skill or a screenshot at phone, tablet and desktop widths, in the important states. Fix what you see before you say it is done.
