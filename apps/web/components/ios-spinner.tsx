const BARS = 12;

type IosSpinnerProps = {
  size?: number;
  className?: string;
  label?: string;
};

export function IosSpinner({
  size = 20,
  className = "",
  label = "Loading",
}: IosSpinnerProps) {
  return (
    <span
      role="status"
      aria-label={label}
      className={`relative inline-block ${className}`}
      style={{ width: size, height: size }}
    >
      {Array.from({ length: BARS }).map((_, index) => (
        <span
          key={index}
          className="absolute inset-0"
          style={{ transform: `rotate(${(index * 360) / BARS}deg)` }}
        >
          <span
            className="absolute left-1/2 top-0 -translate-x-1/2 rounded-full bg-current"
            style={{
              width: Math.max(1.5, size * 0.1),
              height: size * 0.28,
              animation: "ios-spinner-fade 1s linear infinite",
              animationDelay: `${-(index / BARS)}s`,
            }}
          />
        </span>
      ))}
    </span>
  );
}
