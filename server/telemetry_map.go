package main

type truckV1 struct {
	Id                           *string     `json:"id"`
	Make                         *string     `json:"make"`
	Model                        *string     `json:"model"`
	LicensePlate                 *string     `json:"licensePlate"`
	LicensePlateCountryId        *string     `json:"licensePlateCountryId"`
	LicensePlateCountry          *string     `json:"licensePlateCountry"`
	Speed                        F           `json:"speed"`
	CruiseControlOn              bool        `json:"cruiseControlOn"`
	CruiseControlSpeed           F           `json:"cruiseControlSpeed"`
	Odometer                     F           `json:"odometer"`
	Gear                         int32       `json:"gear"`
	DisplayedGear                int32       `json:"displayedGear"`
	ForwardGears                 int32       `json:"forwardGears"`
	ReverseGears                 int32       `json:"reverseGears"`
	EngineRpm                    F           `json:"engineRpm"`
	EngineRpmMax                 F           `json:"engineRpmMax"`
	Fuel                         F           `json:"fuel"`
	FuelCapacity                 F           `json:"fuelCapacity"`
	FuelAverageConsumption       F           `json:"fuelAverageConsumption"`
	FuelRange                    F           `json:"fuelRange"`
	WearEngine                   F           `json:"wearEngine"`
	WearTransmission             F           `json:"wearTransmission"`
	WearCabin                    F           `json:"wearCabin"`
	WearChassis                  F           `json:"wearChassis"`
	WearWheels                   F           `json:"wearWheels"`
	UserSteer                    F           `json:"userSteer"`
	UserThrottle                 F           `json:"userThrottle"`
	UserBrake                    F           `json:"userBrake"`
	UserClutch                   F           `json:"userClutch"`
	GameSteer                    F           `json:"gameSteer"`
	GameThrottle                 F           `json:"gameThrottle"`
	GameBrake                    F           `json:"gameBrake"`
	GameClutch                   F           `json:"gameClutch"`
	RetarderBrake                int32       `json:"retarderBrake"`
	RetarderStepCount            int32       `json:"retarderStepCount"`
	ShifterSlot                  int32       `json:"shifterSlot"`
	ShifterType                  *string     `json:"shifterType"`
	EngineOn                     bool        `json:"engineOn"`
	ElectricOn                   bool        `json:"electricOn"`
	WipersOn                     bool        `json:"wipersOn"`
	ParkBrakeOn                  bool        `json:"parkBrakeOn"`
	MotorBrakeOn                 bool        `json:"motorBrakeOn"`
	AirPressure                  F           `json:"airPressure"`
	AirPressureWarningOn         bool        `json:"airPressureWarningOn"`
	AirPressureWarningValue      F           `json:"airPressureWarningValue"`
	AirPressureEmergencyOn       bool        `json:"airPressureEmergencyOn"`
	AirPressureEmergencyValue    F           `json:"airPressureEmergencyValue"`
	BrakeTemperature             F           `json:"brakeTemperature"`
	Adblue                       F           `json:"adblue"`
	AdblueCapacity               F           `json:"adblueCapacity"`
	OilTemperature               F           `json:"oilTemperature"`
	OilPressure                  F           `json:"oilPressure"`
	OilPressureWarningOn         bool        `json:"oilPressureWarningOn"`
	OilPressureWarningValue      F           `json:"oilPressureWarningValue"`
	WaterTemperature             F           `json:"waterTemperature"`
	WaterTemperatureWarningOn    bool        `json:"waterTemperatureWarningOn"`
	WaterTemperatureWarningValue F           `json:"waterTemperatureWarningValue"`
	BatteryVoltage               F           `json:"batteryVoltage"`
	BatteryVoltageWarningOn      bool        `json:"batteryVoltageWarningOn"`
	BatteryVoltageWarningValue   F           `json:"batteryVoltageWarningValue"`
	LightsDashboardValue         F           `json:"lightsDashboardValue"`
	LightsDashboardOn            bool        `json:"lightsDashboardOn"`
	BlinkerLeftActive            bool        `json:"blinkerLeftActive"`
	BlinkerRightActive           bool        `json:"blinkerRightActive"`
	BlinkerLeftOn                bool        `json:"blinkerLeftOn"`
	BlinkerRightOn               bool        `json:"blinkerRightOn"`
	LightsParkingOn              bool        `json:"lightsParkingOn"`
	LightsBeamLowOn              bool        `json:"lightsBeamLowOn"`
	LightsBeamHighOn             bool        `json:"lightsBeamHighOn"`
	LightsAuxFrontOn             bool        `json:"lightsAuxFrontOn"`
	LightsAuxRoofOn              bool        `json:"lightsAuxRoofOn"`
	LightsBeaconOn               bool        `json:"lightsBeaconOn"`
	LightsBrakeOn                bool        `json:"lightsBrakeOn"`
	LightsReverseOn              bool        `json:"lightsReverseOn"`
	Placement                    placementV1 `json:"placement"`
	Acceleration                 vectorV1    `json:"acceleration"`
	Head                         vectorV1    `json:"head"`
	Cabin                        vectorV1    `json:"cabin"`
	Hook                         vectorV1    `json:"hook"`
}

func mapTruck(r raw) truckV1 {
	return truckV1{
		Id:                           r.s(o_config_s_truckBrandId),
		Make:                         r.s(o_config_s_truckBrand),
		Model:                        r.s(o_config_s_truckName),
		LicensePlate:                 r.s(o_config_s_truckLicensePlate),
		LicensePlateCountryId:        r.s(o_config_s_truckLicensePlateCountryId),
		LicensePlateCountry:          r.s(o_config_s_truckLicensePlateCountry),
		Speed:                        kph(r.f32(o_truck_f_speed)),
		CruiseControlOn:              r.b(o_truck_b_cruiseControl),
		CruiseControlSpeed:           kph(r.f32(o_truck_f_cruiseControlSpeed)),
		Odometer:                     F(r.f32(o_truck_f_truckOdometer)),
		Gear:                         r.i32(o_truck_i_gear),
		DisplayedGear:                r.i32(o_truck_i_gearDashboard),
		ForwardGears:                 r.i32(o_config_ui_gears),
		ReverseGears:                 r.i32(o_config_ui_gears_reverse),
		EngineRpm:                    F(r.f32(o_truck_f_engineRpm)),
		EngineRpmMax:                 F(r.f32(o_config_f_engineRpmMax)),
		Fuel:                         F(r.f32(o_truck_f_fuel)),
		FuelCapacity:                 F(r.f32(o_config_f_fuelCapacity)),
		FuelAverageConsumption:       F(r.f32(o_truck_f_fuelAvgConsumption)),
		FuelRange:                    F(r.f32(o_truck_f_fuelRange)),
		WearEngine:                   F(r.f32(o_truck_f_wearEngine)),
		WearTransmission:             F(r.f32(o_truck_f_wearTransmission)),
		WearCabin:                    F(r.f32(o_truck_f_wearCabin)),
		WearChassis:                  F(r.f32(o_truck_f_wearChassis)),
		WearWheels:                   F(r.f32(o_truck_f_wearWheels)),
		UserSteer:                    F(r.f32(o_truck_f_userSteer)),
		UserThrottle:                 F(r.f32(o_truck_f_userThrottle)),
		UserBrake:                    F(r.f32(o_truck_f_userBrake)),
		UserClutch:                   F(r.f32(o_truck_f_userClutch)),
		GameSteer:                    F(r.f32(o_truck_f_gameSteer)),
		GameThrottle:                 F(r.f32(o_truck_f_gameThrottle)),
		GameBrake:                    F(r.f32(o_truck_f_gameBrake)),
		GameClutch:                   F(r.f32(o_truck_f_gameClutch)),
		RetarderBrake:                r.i32(o_truck_ui_retarderBrake),
		RetarderStepCount:            r.i32(o_config_ui_retarderStepCount),
		ShifterSlot:                  r.i32(o_truck_ui_shifterSlot),
		ShifterType:                  shifterType(r),
		EngineOn:                     r.b(o_truck_b_engineEnabled),
		ElectricOn:                   r.b(o_truck_b_electricEnabled),
		WipersOn:                     r.b(o_truck_b_wipers),
		ParkBrakeOn:                  r.b(o_truck_b_parkBrake),
		MotorBrakeOn:                 r.b(o_truck_b_motorBrake),
		AirPressure:                  F(r.f32(o_truck_f_airPressure)),
		AirPressureWarningOn:         r.b(o_truck_b_airPressureWarning),
		AirPressureWarningValue:      F(r.f32(o_config_f_airPressureWarning)),
		AirPressureEmergencyOn:       r.b(o_truck_b_airPressureEmergency),
		AirPressureEmergencyValue:    F(r.f32(o_config_f_airPressurEmergency)),
		BrakeTemperature:             F(r.f32(o_truck_f_brakeTemperature)),
		Adblue:                       F(r.f32(o_truck_f_adblue)),
		AdblueCapacity:               F(r.f32(o_config_f_adblueCapacity)),
		OilTemperature:               F(r.f32(o_truck_f_oilTemperature)),
		OilPressure:                  F(r.f32(o_truck_f_oilPressure)),
		OilPressureWarningOn:         r.b(o_truck_b_oilPressureWarning),
		OilPressureWarningValue:      F(r.f32(o_config_f_oilPressureWarning)),
		WaterTemperature:             F(r.f32(o_truck_f_waterTemperature)),
		WaterTemperatureWarningOn:    r.b(o_truck_b_waterTemperatureWarning),
		WaterTemperatureWarningValue: F(r.f32(o_config_f_waterTemperatureWarning)),
		BatteryVoltage:               F(r.f32(o_truck_f_batteryVoltage)),
		BatteryVoltageWarningOn:      r.b(o_truck_b_batteryVoltageWarning),
		BatteryVoltageWarningValue:   F(r.f32(o_config_f_batteryVoltageWarning)),
		LightsDashboardValue:         F(r.f32(o_truck_f_lightsDashboard)),
		LightsDashboardOn:            r.f32(o_truck_f_lightsDashboard) > 0,
		BlinkerLeftActive:            r.b(o_truck_b_blinkerLeftActive),
		BlinkerRightActive:           r.b(o_truck_b_blinkerRightActive),
		BlinkerLeftOn:                r.b(o_truck_b_blinkerLeftOn),
		BlinkerRightOn:               r.b(o_truck_b_blinkerRightOn),
		LightsParkingOn:              r.b(o_truck_b_lightsParking),
		LightsBeamLowOn:              r.b(o_truck_b_lightsBeamLow),
		LightsBeamHighOn:             r.b(o_truck_b_lightsBeamHigh),
		LightsAuxFrontOn:             r.u32(o_truck_ui_lightsAuxFront) != 0,
		LightsAuxRoofOn:              r.u32(o_truck_ui_lightsAuxRoof) != 0,
		LightsBeaconOn:               r.b(o_truck_b_lightsBeacon),
		LightsBrakeOn:                r.b(o_truck_b_lightsBrake),
		LightsReverseOn:              r.b(o_truck_b_lightsReverse),
		Placement:                    placement(r, o_truck_dp_coordinateX),
		Acceleration:                 vector(r, o_truck_fv_lv_accelerationX),
		Head:                         vector(r, o_config_fv_headPositionX),
		Cabin:                        vector(r, o_config_fv_cabinPositionX),
		Hook:                         vector(r, o_config_fv_truckHookPositionX),
	}
}

type trailerV1 struct {
	Attached              bool        `json:"attached"`
	Id                    *string     `json:"id"`
	Name                  *string     `json:"name"`
	BrandId               *string     `json:"brandId"`
	Brand                 *string     `json:"brand"`
	LicensePlate          *string     `json:"licensePlate"`
	LicensePlateCountryId *string     `json:"licensePlateCountryId"`
	LicensePlateCountry   *string     `json:"licensePlateCountry"`
	WearChassis           F           `json:"wearChassis"`
	WearWheels            F           `json:"wearWheels"`
	WearBody              F           `json:"wearBody"`
	CargoDamage           F           `json:"cargoDamage"`
	Placement             placementV1 `json:"placement"`
}

func mapTrailer(r raw, at int) trailerV1 {
	return trailerV1{
		Attached:              r.b(at + t_attached),
		Id:                    r.s(at + t_id),
		Name:                  r.s(at + t_name),
		BrandId:               r.s(at + t_brandId),
		Brand:                 r.s(at + t_brand),
		LicensePlate:          r.s(at + t_licensePlate),
		LicensePlateCountryId: r.s(at + t_licensePlateCountryId),
		LicensePlateCountry:   r.s(at + t_licensePlateCountry),
		WearChassis:           F(r.f32(at + t_wearChassis)),
		WearWheels:            F(r.f32(at + t_wearWheels)),
		WearBody:              F(r.f32(at + t_wearBody)),
		CargoDamage:           F(r.f32(at + t_cargoDamage)),
		Placement:             placement(r, at+t_worldX),
	}
}

type jobV1 struct {
	Income               int32    `json:"income"`
	DeadlineTime         gameDate `json:"deadlineTime"`
	RemainingTime        gameDate `json:"remainingTime"`
	PlannedDistanceKm    int32    `json:"plannedDistanceKm"`
	SourceCityId         *string  `json:"sourceCityId"`
	SourceCity           *string  `json:"sourceCity"`
	SourceCompanyId      *string  `json:"sourceCompanyId"`
	SourceCompany        *string  `json:"sourceCompany"`
	DestinationCityId    *string  `json:"destinationCityId"`
	DestinationCity      *string  `json:"destinationCity"`
	DestinationCompanyId *string  `json:"destinationCompanyId"`
	DestinationCompany   *string  `json:"destinationCompany"`
	CargoId              *string  `json:"cargoId"`
	Cargo                *string  `json:"cargo"`
	CargoMass            F        `json:"cargoMass"`
	UnitCount            int32    `json:"unitCount"`
	JobMarket            *string  `json:"jobMarket"`
	CargoLoaded          *bool    `json:"cargoLoaded"`
}

func mapJob(r raw) jobV1 {
	return jobV1{
		Income:               int32(r.u64(o_config_ull_jobIncome)),
		DeadlineTime:         minutesDate(r.u32(o_config_ui_time_abs_delivery)),
		RemainingTime:        remaining(r, r.u32(o_config_ui_time_abs_delivery)),
		PlannedDistanceKm:    r.i32(o_config_ui_plannedDistanceKm),
		SourceCityId:         r.s(o_config_s_citySrcId),
		SourceCity:           r.s(o_config_s_citySrc),
		SourceCompanyId:      r.s(o_config_s_compSrcId),
		SourceCompany:        r.s(o_config_s_compSrc),
		DestinationCityId:    r.s(o_config_s_cityDstId),
		DestinationCity:      r.s(o_config_s_cityDst),
		DestinationCompanyId: r.s(o_config_s_compDstId),
		DestinationCompany:   r.s(o_config_s_compDst),
		CargoId:              r.s(o_config_s_cargoId),
		Cargo:                r.s(o_config_s_cargo),
		CargoMass:            F(r.f32(o_config_f_cargoMass)),
		UnitCount:            r.i32(o_config_ui_unitCount),
		JobMarket:            enumName(r.str(o_config_s_jobMarket, 32), jobMarkets),
		CargoLoaded:          boolPtr(r.b(o_config_b_isCargoLoaded)),
	}
}

type carJobV1 struct {
	OnJob                         bool      `json:"onJob"`
	Finished                      bool      `json:"finished"`
	Cancelled                     bool      `json:"cancelled"`
	Delivered                     bool      `json:"delivered"`
	CargoId                       *string   `json:"cargoId"`
	Cargo                         *string   `json:"cargo"`
	UnitCount                     uint32    `json:"unitCount"`
	CityDestinationId             *string   `json:"cityDestinationId"`
	CityDestination               *string   `json:"cityDestination"`
	CompanyDestinationId          *string   `json:"companyDestinationId"`
	CompanyDestination            *string   `json:"companyDestination"`
	CitySourceId                  *string   `json:"citySourceId"`
	CitySource                    *string   `json:"citySource"`
	CompanySourceId               *string   `json:"companySourceId"`
	CompanySource                 *string   `json:"companySource"`
	Income                        uint64    `json:"income"`
	DeliveryTime                  gameDate  `json:"deliveryTime"`
	RemainingDeliveryTime         gameDate  `json:"remainingDeliveryTime"`
	PlannedDistanceKm             uint32    `json:"plannedDistanceKm"`
	Market                        string    `json:"market"`
	CustomerPrioTime              bool      `json:"customerPrioTime"`
	CustomerPrioCargoHandling     bool      `json:"customerPrioCargoHandling"`
	CustomerPrioVehicleAppearance bool      `json:"customerPrioVehicleAppearance"`
	StartingTime                  *gameDate `json:"startingTime"`
	FinishedTime                  *gameDate `json:"finishedTime"`
	DeliveredRevenue              int64     `json:"deliveredRevenue"`
	DeliveredEarnedXp             int32     `json:"deliveredEarnedXp"`
	DeliveredCargoDamage          F         `json:"deliveredCargoDamage"`
	DeliveredVehicleDamage        F         `json:"deliveredVehicleDamage"`
	DeliveredDistanceKm           F         `json:"deliveredDistanceKm"`
	DeliveredArrivalTime          *gameDate `json:"deliveredArrivalTime"`
	CancelledPenalty              int64     `json:"cancelledPenalty"`
}

func mapCarJob(r raw) carJobV1 {
	return carJobV1{
		OnJob:                         r.b(o_carJob_b_onCarJob),
		Finished:                      r.b(o_carJob_b_carJobFinished),
		Cancelled:                     r.b(o_carJob_b_carJobCancelled),
		Delivered:                     r.b(o_carJob_b_carJobDelivered),
		CargoId:                       r.s(o_carJob_s_cargoId),
		Cargo:                         r.s(o_carJob_s_cargo),
		UnitCount:                     r.u32(o_carJob_i_unitCount),
		CityDestinationId:             r.s(o_carJob_s_cityDstId),
		CityDestination:               r.s(o_carJob_s_cityDst),
		CompanyDestinationId:          r.s(o_carJob_s_compDstId),
		CompanyDestination:            r.s(o_carJob_s_compDst),
		CitySourceId:                  r.s(o_carJob_s_citySrcId),
		CitySource:                    r.s(o_carJob_s_citySrc),
		CompanySourceId:               r.s(o_carJob_s_compSrcId),
		CompanySource:                 r.s(o_carJob_s_compSrc),
		Income:                        r.u64(o_carJob_ll_income),
		DeliveryTime:                  minutesDate(r.u32(o_carJob_i_deliveryTime)),
		RemainingDeliveryTime:         remaining(r, r.u32(o_carJob_i_deliveryTime)),
		PlannedDistanceKm:             r.u32(o_carJob_i_plannedDistanceKm),
		Market:                        r.str(o_carJob_s_market, 32),
		CustomerPrioTime:              r.b(o_carJob_b_customerPrioTime),
		CustomerPrioCargoHandling:     r.b(o_carJob_b_customerPrioCargoHandling),
		CustomerPrioVehicleAppearance: r.b(o_carJob_b_customerPrioVehicleAppearance),
		StartingTime:                  optionalDate(r.u32(o_carJob_i_startingTime)),
		FinishedTime:                  optionalDate(r.u32(o_carJob_i_finishedTime)),
		DeliveredRevenue:              r.i64(o_carJob_ll_deliveredRevenue),
		DeliveredEarnedXp:             r.i32(o_carJob_i_deliveredEarnedXp),
		DeliveredCargoDamage:          F(r.f32(o_carJob_i_deliveredCargoDamage)),
		DeliveredVehicleDamage:        F(r.f32(o_carJob_i_deliveredVehicleDamage)),
		DeliveredDistanceKm:           F(r.f32(o_carJob_i_deliveredDistanceKm)),
		DeliveredArrivalTime:          optionalDate(r.u32(o_carJob_i_deliveredDeliveryTime)),
		CancelledPenalty:              r.i64(o_carJob_ll_cancelledPenalty),
	}
}

type navigationV1 struct {
	EstimatedTime     gameDate `json:"estimatedTime"`
	EstimatedDistance int32    `json:"estimatedDistance"`
	SpeedLimit        int32    `json:"speedLimit"`
}

func mapNavigation(r raw) navigationV1 {
	return navigationV1{
		EstimatedTime:     secondsDate(r.f32(o_truck_f_routeTime)),
		EstimatedDistance: toInt(r.f32(o_truck_f_routeDistance)),
		SpeedLimit:        toInt(float32(kph(r.f32(o_truck_f_speedLimit)))),
	}
}

type jobDeliveredV1 struct {
	Revenue      int64     `json:"revenue"`
	EarnedXp     int32     `json:"earnedXp"`
	CargoDamage  F         `json:"cargoDamage"`
	DistanceKm   F         `json:"distanceKm"`
	DeliveryTime uint32    `json:"deliveryTime"`
	AutoParked   bool      `json:"autoParked"`
	AutoLoaded   bool      `json:"autoLoaded"`
	StartedTime  *gameDate `json:"startedTime"`
	FinishedTime *gameDate `json:"finishedTime"`
}

type jobCancelledV1 struct {
	Penalty      int64     `json:"penalty"`
	StartedTime  *gameDate `json:"startedTime"`
	FinishedTime *gameDate `json:"finishedTime"`
}

type busJobCompletedV1 struct {
	Revenue      int64  `json:"revenue"`
	EarnedXp     int32  `json:"earnedXp"`
	Satisfaction F      `json:"satisfaction"`
	DistanceKm   F      `json:"distanceKm"`
	DeliveryTime uint32 `json:"deliveryTime"`
}

type finedV1 struct {
	Amount  int64   `json:"amount"`
	Offence *string `json:"offence"`
}

type tollgateV1 struct {
	PayAmount int64 `json:"payAmount"`
}

type transportV1 struct {
	PayAmount  int64   `json:"payAmount"`
	SourceName *string `json:"sourceName"`
	TargetName *string `json:"targetName"`
}

type refuelV1 struct {
	Amount F `json:"amount"`
}

type gameplayV1 struct {
	OnJob                  bool              `json:"onJob"`
	JobFinished            bool              `json:"jobFinished"`
	JobCancelled           bool              `json:"jobCancelled"`
	JobDelivered           bool              `json:"jobDelivered"`
	Fined                  bool              `json:"fined"`
	Tollgate               bool              `json:"tollgate"`
	Ferry                  bool              `json:"ferry"`
	Train                  bool              `json:"train"`
	Refuel                 bool              `json:"refuel"`
	RefuelPayed            bool              `json:"refuelPayed"`
	JobDeliveredDetails    jobDeliveredV1    `json:"jobDeliveredDetails"`
	JobCancelledDetails    jobCancelledV1    `json:"jobCancelledDetails"`
	FinedDetails           finedV1           `json:"finedDetails"`
	TollgateDetails        tollgateV1        `json:"tollgateDetails"`
	FerryDetails           transportV1       `json:"ferryDetails"`
	TrainDetails           transportV1       `json:"trainDetails"`
	RefuelDetails          refuelV1          `json:"refuelDetails"`
	BusJobCompleted        bool              `json:"busJobCompleted"`
	BusJobCompletedDetails busJobCompletedV1 `json:"busJobCompletedDetails"`
	BusJobCancelled        bool              `json:"busJobCancelled"`
	BusJobCancelledDetails jobCancelledV1    `json:"busJobCancelledDetails"`
}

func mapGameplay(r raw) gameplayV1 {
	return gameplayV1{
		OnJob:                  r.b(o_special_b_onJob),
		JobFinished:            r.b(o_special_b_jobFinished),
		JobCancelled:           r.b(o_special_b_jobCancelled),
		JobDelivered:           r.b(o_special_b_jobDelivered),
		Fined:                  r.b(o_special_b_fined),
		Tollgate:               r.b(o_special_b_tollgate),
		Ferry:                  r.b(o_special_b_ferry),
		Train:                  r.b(o_special_b_train),
		Refuel:                 r.b(o_special_b_refuel),
		RefuelPayed:            r.b(o_special_b_refuelPayed),
		JobDeliveredDetails:    jobDeliveredV1{Revenue: r.i64(o_gameplay_ll_jobDeliveredRevenue), EarnedXp: r.i32(o_gameplay_i_jobDeliveredEarnedXp), CargoDamage: F(r.f32(o_gameplay_f_jobDeliveredCargoDamage)), DistanceKm: F(r.f32(o_gameplay_f_jobDeliveredDistanceKm)), DeliveryTime: r.u32(o_gameplay_ui_jobDeliveredDeliveryTime), AutoParked: r.b(o_gameplay_b_jobDeliveredAutoparkUsed), AutoLoaded: r.b(o_gameplay_b_jobDeliveredAutoloadUsed), StartedTime: optionalDate(r.u32(o_gameplay_ui_jobStartingTime)), FinishedTime: optionalDate(r.u32(o_gameplay_ui_jobFinishedTime))},
		JobCancelledDetails:    jobCancelledV1{r.i64(o_gameplay_ll_jobCancelledPenalty), optionalDate(r.u32(o_gameplay_ui_jobStartingTime)), optionalDate(r.u32(o_gameplay_ui_jobFinishedTime))},
		FinedDetails:           finedV1{r.i64(o_gameplay_ll_fineAmount), enumName(r.str(o_gameplay_s_fineOffence, 32), offences)},
		TollgateDetails:        tollgateV1{r.i64(o_gameplay_ll_tollgatePayAmount)},
		FerryDetails:           transportV1{r.i64(o_gameplay_ll_ferryPayAmount), r.s(o_gameplay_s_ferrySourceName), r.s(o_gameplay_s_ferryTargetName)},
		TrainDetails:           transportV1{r.i64(o_gameplay_ll_trainPayAmount), r.s(o_gameplay_s_trainSourceName), r.s(o_gameplay_s_trainTargetName)},
		RefuelDetails:          refuelV1{F(r.f32(o_gameplay_f_refuelAmount))},
		BusJobCompleted:        r.b(o_busJobEvents_busJobCompleted),
		BusJobCompletedDetails: busJobCompletedV1{Revenue: r.i64(o_busJobEvents_completedRevenue), EarnedXp: r.i32(o_busJobEvents_completedEarnedXp), Satisfaction: F(r.f32(o_busJobEvents_completedPassengerSatisfaction)), DistanceKm: F(r.f32(o_busJobEvents_completedDistanceKm)), DeliveryTime: r.u32(o_busJobEvents_completedDeliveryTime)},
		BusJobCancelled:        r.b(o_busJobEvents_busJobCancelled),
		BusJobCancelledDetails: jobCancelledV1{Penalty: r.i64(o_busJobEvents_cancelledPenalty)},
	}
}
