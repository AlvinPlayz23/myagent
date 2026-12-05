pub const Button = struct {
    pressed: bool = false,
    focused: bool = false,

    pub fn press(self: *Button) void {
        self.pressed = true;
    }

    /// Returns true only when a press is released inside the button.
    pub fn release(self: *Button, inside: bool) bool {
        const activate = self.pressed and inside;
        self.pressed = false;
        return activate;
    }

    pub fn cancel(self: *Button) void {
        self.pressed = false;
    }

    pub fn setFocused(self: *Button, focused: bool) void {
        self.focused = focused;
    }
};

pub const Checkbox = struct {
    checked: bool = false,

    pub fn set(self: *Checkbox, checked: bool) void {
        self.checked = checked;
    }

    pub fn toggle(self: *Checkbox) bool {
        self.checked = !self.checked;
        return self.checked;
    }
};

pub const Slider = struct {
    min: f32,
    max: f32,
    value: f32,

    pub fn init(minimum: f32, maximum: f32, initial: f32) Slider {
        const lower = @min(minimum, maximum);
        const upper = @max(minimum, maximum);
        var slider = Slider{ .min = lower, .max = upper, .value = lower };
        slider.setValue(initial);
        return slider;
    }

    pub fn setValue(self: *Slider, value: f32) void {
        if (!(value >= self.min)) {
            self.value = self.min;
        } else if (value > self.max) {
            self.value = self.max;
        } else {
            self.value = value;
        }
    }

    /// Maps a pointer position over a horizontal track to the slider range.
    pub fn setFromPosition(self: *Slider, position: f32, track_start: f32, track_width: f32) void {
        if (!(track_width > 0)) return;
        var ratio = (position - track_start) / track_width;
        if (!(ratio >= 0)) ratio = 0;
        if (ratio > 1) ratio = 1;
        self.setValue(self.min + (self.max - self.min) * ratio);
    }

    pub fn step(self: *Slider, direction: i32, amount: f32) void {
        self.setValue(self.value + @as(f32, @floatFromInt(direction)) * amount);
    }

    pub fn normalized(self: *const Slider) f32 {
        if (!(self.max > self.min)) return 0;
        return (self.value - self.min) / (self.max - self.min);
    }
};

test "button activates only on release inside and checkbox toggles" {
    var button = Button{};
    button.press();
    try @import("std").testing.expect(!button.release(false));
    button.press();
    try @import("std").testing.expect(button.release(true));
    try @import("std").testing.expect(!button.pressed);

    var checkbox = Checkbox{};
    try @import("std").testing.expect(checkbox.toggle());
    try @import("std").testing.expect(!checkbox.toggle());
}

test "slider maps, steps, and clamps values" {
    var slider = Slider.init(10, 0, -1);
    try @import("std").testing.expectEqual(@as(f32, 0), slider.value);
    slider.setFromPosition(75, 0, 100);
    try @import("std").testing.expectEqual(@as(f32, 7.5), slider.value);
    slider.step(1, 1);
    try @import("std").testing.expectEqual(@as(f32, 8.5), slider.value);
    slider.setValue(50);
    try @import("std").testing.expectEqual(@as(f32, 10), slider.value);
    try @import("std").testing.expectEqual(@as(f32, 1), slider.normalized());
}
