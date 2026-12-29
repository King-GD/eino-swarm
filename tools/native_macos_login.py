"""Geometry for the private Screen Sharing adapter. No account secrets or input."""

from itertools import groupby
from statistics import mean


def pixels(image, box):
    region = image.crop(box).convert("L")
    return region.tobytes()


def glyph(image, box, contrast):
    data = pixels(image, box)
    threshold = mean(data) + contrast
    return [v > threshold for v in data]


def distance(a, b):
    return sum(x != y for x, y in zip(a, b)) / len(a)


def locate(frame, reference):
    """Find the enrolled avatar and user label together, independent of wallpaper."""
    width, height = frame.size
    if reference.size != (1920, 925) or width < 1280 or height < 720:
        raise ValueError("Missing enrollment or narrow desktop")
    avatar = pixels(reference, (945, 735, 975, 765))
    user = glyph(reference, (953, 791, 967, 803), 45)
    matches = []
    for x in {width // 2, (width + 1) // 2}:
        for y in range(height - 260, height - 120):
            sample = pixels(frame, (x - 15, y - 15, x + 15, y + 15))
            if sum(abs(a - b) for a, b in zip(sample, avatar)) > len(sample) * 7:
                continue
            for dy in range(44, 52):
                label = glyph(frame, (x - 7, y + dy - 6, x + 7, y + dy + 6), 45)
                if distance(user, label) <= 0.09:
                    matches.append((x, y + dy))
    if len(matches) != 1:
        raise ValueError("Cannot uniquely identify enrolled guest login")
    x, label = matches[0]
    return x, label + 38


def empty_field(frame, reference, center):
    x, y = center
    expected = glyph(reference, (895, 829, 945, 841), 14)
    matches = []
    for offset in range(-7, 8):
        box = (x - 65, y + offset - 6, x - 15, y + offset + 6)
        if (
            min(
                distance(glyph(frame, box, threshold), expected)
                for threshold in (8, 14, 20, 26)
            )
            < 0.075
        ):
            matches.append((x, y + offset))
    if len(matches) != 1:
        raise ValueError("Empty field glyph not confirmed")
    return matches[0]


def masked_count(frame, center):
    """Ignore a narrow blinking caret. Require a full run of uniform dots."""
    x, y = center
    region = frame.crop((x - 68, y - 7, x + 68, y + 8)).convert("L")
    lit = []
    for col in range(region.width):
        baseline = region.getpixel((col, 0))
        count = sum(
            region.getpixel((col, row)) > baseline + 55 for row in range(region.height)
        )
        lit.append(2 <= count <= 8)
    widths = [len(list(group)) for on, group in groupby(lit) if on]
    if any(w > 8 or w < 4 and i != len(widths) - 1 for i, w in enumerate(widths)):
        raise ValueError("Unexpected masked field")
    return sum(4 <= w <= 8 for w in widths)
