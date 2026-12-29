// Horizontal bars with one or two series. The table under each chart holds the same numbers.
export const Bars = ({ title, unit, max, series, rows }) => {
  const space = unit === "%" ? "" : " ";
  return (
    <figure className="tk-bars" aria-label={title}>
      <figcaption>{title}</figcaption>
      {series.length > 1 && (
        <div className="tk-bars-legend" role="list">
          {series.map((name, i) => (
            <span className="tk-bars-name" role="listitem" key={name}>
              <span className={"tk-bars-key tk-s" + (i + 1)} />
              {name}
            </span>
          ))}
        </div>
      )}
      {rows.map((row) => (
        <div className="tk-bars-row" key={row.label}>
          <span className="tk-bars-label">{row.label}</span>
          <span className="tk-bars-track">
            {row.values.map((value, i) =>
              value ? (
                <span
                  className={"tk-bars-bar tk-s" + (i + 1)}
                  key={series[i]}
                  style={{ width: "calc((100% - 5.75rem) * " + value / max + ")" }}
                  data-tip={series[i] + ": " + value.toLocaleString("en-US") + space + unit}
                  tabIndex={0}
                />
              ) : null,
            )}
            <span className="tk-bars-value">{row.total + space + unit}</span>
          </span>
        </div>
      ))}
    </figure>
  );
};
